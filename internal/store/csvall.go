// SPDX-License-Identifier: MIT

package store

import (
	"archive/zip"
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/csvsafe"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/txncsv"
)

type csvSheet struct {
	name string
	rows [][]string
	raw  []byte // pre-rendered CSV bytes (e.g. transactions.csv)
}

// ExportAllCSV writes every table of ds as RFC 4180, UTF-8 BOM, formula-guarded CSV files inside
// a deterministic ZIP archive so spreadsheets and external tools can inspect the whole household.
func ExportAllCSV(ds Dataset) ([]byte, error) {
	units := ds.Settings.TwoDecimals
	acctNames := make(map[string]string, len(ds.Accounts))
	for _, a := range ds.Accounts {
		acctNames[a.ID] = a.Name
	}
	catNames, catPaths := categoryExportNames(ds.Categories)
	txnsCSV, err := txncsv.Write(ds.Transactions, txncsv.Names{
		Accounts:      acctNames,
		Categories:    catNames,
		CategoryPaths: catPaths,
	}, units)
	if err != nil {
		return nil, fmt.Errorf("store: export all csv transactions: %w", err)
	}
	sheets := []csvSheet{
		{name: "accounts.csv", rows: accountsCSVRows(ds.Accounts, units)},
		{name: "categories.csv", rows: categoriesCSVRows(ds.Categories)},
		{name: "transactions.csv", raw: txnsCSV},
		{name: "txn_links.csv", rows: txnLinksCSVRows(ds.TxnLinks)},
		{name: "budgets.csv", rows: budgetsCSVRows(ds.Budgets, units)},
		{name: "goals.csv", rows: goalsCSVRows(ds.Goals, units)},
		{name: "recurring.csv", rows: recurringCSVRows(ds.Recurring, units)},
		{name: "balance_snapshots.csv", rows: snapshotsCSVRows(ds.BalanceSnapshots, acctNames, units)},
		{name: "holdings.csv", rows: holdingsCSVRows(ds.Holdings, units)},
		{name: "realized_sales.csv", rows: salesCSVRows(ds.RealizedSales, units)},
		{name: "tasks.csv", rows: tasksCSVRows(ds.Tasks)},
		{name: "members.csv", rows: membersCSVRows(ds.Members)},
		{name: "events.csv", rows: eventsCSVRows(ds.Events, units)},
		{name: "rules.csv", rows: rulesCSVRows(ds.Rules)},
		{name: "institutions.csv", rows: institutionsCSVRows(ds.Institutions)},
		{name: "shared_expenses.csv", rows: sharedExpensesCSVRows(ds.SharedExpenses)},
		{name: "settlements.csv", rows: settlementsCSVRows(ds.Settlements, units)},
		{name: "earmarks.csv", rows: earmarksCSVRows(ds.Earmarks, units)},
		{name: "documents.csv", rows: documentsCSVRows(ds.Documents)},
		{name: "settings.csv", rows: settingsCSVRows(ds)},
	}
	return zipCSVSheets(ds, sheets)
}

func zipCSVSheets(ds Dataset, sheets []csvSheet) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	var summary strings.Builder
	fmt.Fprintf(&summary,
		"CashFlux CSV Export (schemaVersion=%d, baseCurrency=%s)\n\n"+
			"This archive is a spreadsheet extract of your household tables for viewing and analysis.\n"+
			"For a full lossless backup and restore, export JSON or an encrypted .cfbak backup from Settings.\n\nFiles:\n",
		ds.SchemaVersion, ds.Settings.BaseCurrency)
	for _, s := range sheets {
		data := s.raw
		count := len(ds.Transactions)
		if data == nil {
			count = max(0, len(s.rows)-1)
			var err error
			if data, err = csvsafe.File(s.rows); err != nil {
				_ = zw.Close()
				return nil, fmt.Errorf("store: export all csv %s: %w", s.name, err)
			}
		}
		fmt.Fprintf(&summary, "- %s: %d rows\n", s.name, count)
		if err := writeZipEntry(zw, s.name, data); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}
	if err := writeZipEntry(zw, "README.txt", []byte(summary.String())); err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("store: export all csv close zip: %w", err)
	}
	return buf.Bytes(), nil
}

func writeZipEntry(zw *zip.Writer, name string, data []byte) error {
	hdr := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Unix(0, 0).UTC()}
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return fmt.Errorf("store: export all csv header %s: %w", name, err)
	}
	if _, err := w.Write(data); err != nil {
		return fmt.Errorf("store: export all csv write %s: %w", name, err)
	}
	return nil
}

func categoryExportNames(cats []domain.Category) (names, paths map[string]string) {
	names = make(map[string]string, len(cats))
	byID := make(map[string]domain.Category, len(cats))
	for _, c := range cats {
		names[c.ID], byID[c.ID] = c.Name, c
	}
	paths = make(map[string]string, len(cats))
	for _, c := range cats {
		var parts []string
		seen := map[string]bool{}
		for cur, ok := c, true; ok && !seen[cur.ID]; cur, ok = byID[cur.ParentID] {
			seen[cur.ID] = true
			parts = append(parts, cur.Name)
		}
		slices.Reverse(parts)
		paths[c.ID] = strings.Join(parts, " / ")
	}
	return names, paths
}

func guardCells(cells ...string) []string {
	out := make([]string, len(cells))
	for i, c := range cells {
		out[i] = guardCell(c)
	}
	return out
}

func isLeadingIgnore(r rune) bool {
	return r == '\ufeff' || unicode.IsSpace(r)
}

// guardCell applies csvsafe.Cell and also prefixes values whose leading
// whitespace, UTF-8 BOM, or embedded line break precedes a formula trigger.
// Legitimate signed numeric cells (e.g. "-45.25") remain unescaped.
func guardCell(value string) string {
	if csvsafe.NeedsGuard(value) || strings.HasPrefix(value, "'") {
		return csvsafe.Cell(value)
	}
	if hasFormulaTrigger(value) {
		return "'" + value
	}
	return value
}

func hasFormulaTrigger(value string) bool {
	trimmed := strings.TrimLeftFunc(value, isLeadingIgnore)
	if trimmed != value && csvsafe.NeedsGuard(trimmed) {
		return true
	}
	for rest := value; ; {
		idx := strings.IndexAny(rest, "\r\n")
		if idx < 0 {
			return false
		}
		rest = strings.TrimLeftFunc(rest[idx+1:], isLeadingIgnore)
		if csvsafe.NeedsGuard(rest) {
			return true
		}
	}
}

func csvDay(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return dateutil.FormatDate(t)
}

func csvMoney(m money.Money, units currency.Units) string {
	if m.Currency == "" && m.Amount == 0 {
		return ""
	}
	return units.Plain(m)
}

func accountsCSVRows(items []domain.Account, units currency.Units) [][]string {
	rows := [][]string{{
		"id", "name", "type", "class", "currency", "opening_balance", "balance_as_of",
		"institution", "mask", "credit_limit", "min_payment", "due_day", "owner_id",
		"scope", "archived", "exclude_from_net_worth", "notes",
		"sign_convention", "interest_rate_apr", "term_months",
	}}
	for _, a := range items {
		apr := ""
		if rate, ok := a.RateAPR(); ok {
			apr = strconv.FormatFloat(rate, 'f', -1, 64)
		}
		termMonths := ""
		if a.TermMonths > 0 {
			termMonths = strconv.Itoa(a.TermMonths)
		}
		rows = append(rows, guardCells(
			a.ID, a.Name, string(a.Type), string(a.Class), a.Currency,
			csvMoney(a.OpeningBalance, units), csvDay(a.BalanceAsOf), a.Institution, a.Mask,
			csvMoney(a.CreditLimit, units), csvMoney(a.MinPayment, units), strconv.Itoa(a.DueDayOfMonth),
			a.OwnerID, string(a.Scope), strconv.FormatBool(a.Archived), strconv.FormatBool(a.ExcludeFromNetWorth), a.Notes,
			string(a.WithLiabilitySign().LiabilitySign), apr, termMonths,
		))
	}
	return rows
}

func txnLinksCSVRows(items []domain.TxnLink) [][]string {
	sorted := slices.Clone(items)
	slices.SortFunc(sorted, func(a, b domain.TxnLink) int {
		return cmp.Compare(a.ID, b.ID)
	})
	rows := [][]string{{"id", "kind", "txn_ids", "event_id"}}
	for _, l := range sorted {
		rows = append(rows, guardCells(l.ID, string(l.Kind), strings.Join(l.TxnIDs, ";"), l.EventID))
	}
	return rows
}

func categoriesCSVRows(items []domain.Category) [][]string {
	rows := [][]string{{"id", "name", "kind", "parent_id", "icon", "color", "deductible", "tax_line", "category_class", "investment_return"}}
	for _, c := range items {
		rows = append(rows, guardCells(
			c.ID, c.Name, string(c.Kind), c.ParentID, c.Icon, c.Color,
			strconv.FormatBool(c.Deductible), string(c.TaxLine), string(c.CategoryClass), strconv.FormatBool(c.InvestmentReturn),
		))
	}
	return rows
}

func budgetsCSVRows(items []domain.Budget, units currency.Units) [][]string {
	rows := [][]string{{"id", "name", "period", "limit", "currency", "category_id", "category_ids", "owner_id", "scope", "rollover", "rollover_start", "tracking_only", "ended_on"}}
	for _, b := range items {
		rows = append(rows, guardCells(
			b.ID, b.Name, string(b.Period), csvMoney(b.Limit, units), b.Limit.Currency,
			b.CategoryID, strings.Join(b.CategoryIDs, ";"), b.OwnerID, string(b.Scope),
			strconv.FormatBool(b.Rollover), csvDay(b.RolloverStart), strconv.FormatBool(b.TrackingOnly), csvDay(b.EndedOn),
		))
	}
	return rows
}

func goalsCSVRows(items []domain.Goal, units currency.Units) [][]string {
	rows := [][]string{{"id", "name", "kind", "target_amount", "current_amount", "currency", "target_date", "account_id", "owner_id", "scope", "archived"}}
	for _, g := range items {
		rows = append(rows, guardCells(
			g.ID, g.Name, string(g.Kind), csvMoney(g.TargetAmount, units), csvMoney(g.CurrentAmount, units),
			g.TargetAmount.Currency, csvDay(g.TargetDate), g.AccountID, g.OwnerID, string(g.Scope), strconv.FormatBool(g.Archived),
		))
	}
	return rows
}

func recurringCSVRows(items []domain.Recurring, units currency.Units) [][]string {
	rows := [][]string{{"id", "label", "amount", "currency", "cadence", "next_due", "account_id", "category_id", "pays_account_id", "paused", "cancelled_on"}}
	for _, r := range items {
		rows = append(rows, guardCells(
			r.ID, r.Label, csvMoney(r.Amount, units), r.Amount.Currency, string(r.Cadence),
			csvDay(r.NextDue), r.AccountID, r.CategoryID, r.PaysAccountID,
			strconv.FormatBool(r.Paused), csvDay(r.CancelledOn),
		))
	}
	return rows
}

func snapshotsCSVRows(items []domain.BalanceSnapshot, acctNames map[string]string, units currency.Units) [][]string {
	rows := [][]string{{"id", "account_id", "account_name", "balance", "currency", "as_of"}}
	for _, s := range items {
		rows = append(rows, guardCells(
			s.ID, s.AccountID, acctNames[s.AccountID],
			units.Plain(money.New(s.BalanceMinor, s.Currency)), s.Currency, csvDay(s.AsOf),
		))
	}
	return rows
}

func holdingsCSVRows(items []domain.Holding, units currency.Units) [][]string {
	rows := [][]string{{"id", "account_id", "ticker", "name", "shares", "cost_basis", "price_per_share", "currency", "as_of"}}
	for _, h := range items {
		rows = append(rows, guardCells(
			h.ID, h.AccountID, h.Ticker, h.Name, strconv.FormatFloat(h.Shares, 'f', -1, 64),
			units.Plain(money.New(h.CostBasisMinor, h.Currency)),
			units.Plain(money.New(h.CurrentPriceMinorPerShare, h.Currency)),
			h.Currency, csvDay(h.PriceAsOf),
		))
	}
	return rows
}

func salesCSVRows(items []domain.RealizedSale, units currency.Units) [][]string {
	rows := [][]string{{"id", "account_id", "holding_id", "ticker", "name", "date", "shares", "proceeds", "basis", "gain", "currency"}}
	for _, s := range items {
		rows = append(rows, guardCells(
			s.ID, s.AccountID, s.HoldingID, s.Ticker, s.Name, csvDay(s.Date),
			strconv.FormatFloat(s.Shares, 'f', -1, 64),
			units.Plain(money.New(s.ProceedsMinor, s.Currency)),
			units.Plain(money.New(s.BasisMinor, s.Currency)),
			units.Plain(money.New(s.GainMinor, s.Currency)), s.Currency,
		))
	}
	return rows
}

func tasksCSVRows(items []domain.Task) [][]string {
	rows := [][]string{{"id", "title", "status", "priority", "due", "member_id", "recurrence", "notes"}}
	for _, t := range items {
		rows = append(rows, guardCells(
			t.ID, t.Title, string(t.Status), string(t.Priority), csvDay(t.Due), t.MemberID, string(t.Recurrence), t.Notes,
		))
	}
	return rows
}

func membersCSVRows(items []domain.Member) [][]string {
	rows := [][]string{{"id", "name", "role", "color", "is_default"}}
	for _, m := range items {
		rows = append(rows, guardCells(m.ID, m.Name, string(m.Role), m.Color, strconv.FormatBool(m.IsDefault)))
	}
	return rows
}

func eventsCSVRows(items []domain.Event, units currency.Units) [][]string {
	rows := [][]string{{"id", "name", "start", "end", "planned", "currency", "note"}}
	for _, e := range items {
		planned, cur := "", ""
		if e.Planned != nil {
			planned, cur = csvMoney(*e.Planned, units), e.Planned.Currency
		}
		rows = append(rows, guardCells(e.ID, e.Name, csvDay(e.Start), csvDay(e.End), planned, cur, e.Note))
	}
	return rows
}

func rulesCSVRows(items []rules.Rule) [][]string {
	rows := [][]string{{"id", "match", "set_category_id", "set_tags", "rename_desc", "set_bill_account_id", "set_member_id"}}
	for _, r := range items {
		rows = append(rows, guardCells(
			r.ID, r.Match, r.SetCategoryID, strings.Join(r.SetTags, ";"),
			r.RenameDesc, r.SetBillAccountID, r.SetMemberID,
		))
	}
	return rows
}

func institutionsCSVRows(items []domain.Institution) [][]string {
	rows := [][]string{{"id", "name", "support_phone", "support_url", "note"}}
	for _, i := range items {
		rows = append(rows, guardCells(i.ID, i.Name, i.SupportPhone, i.SupportURL, i.Note))
	}
	return rows
}

func sharedExpensesCSVRows(items []domain.SharedExpense) [][]string {
	rows := [][]string{{"id", "desc", "date", "payer_id", "transaction_id", "shares_json"}}
	for _, e := range items {
		raw, _ := json.Marshal(e.Shares)
		rows = append(rows, guardCells(e.ID, e.Desc, csvDay(e.Date), e.PayerID, e.TransactionID, string(raw)))
	}
	return rows
}

func settlementsCSVRows(items []domain.Settlement, units currency.Units) [][]string {
	rows := [][]string{{"id", "from_id", "to_id", "amount", "currency", "date"}}
	for _, s := range items {
		rows = append(rows, guardCells(s.ID, s.FromID, s.ToID, csvMoney(s.Amount, units), s.Amount.Currency, csvDay(s.Date)))
	}
	return rows
}

func earmarksCSVRows(items []domain.Earmark, units currency.Units) [][]string {
	rows := [][]string{{"id", "destination_kind", "destination_id", "from_id", "amount", "currency", "created_at", "note"}}
	for _, e := range items {
		rows = append(rows, guardCells(
			e.ID, e.DestinationKind, e.DestinationID, e.FromID,
			csvMoney(e.Amount, units), e.Currency, csvDay(e.CreatedAt), e.Note,
		))
	}
	return rows
}

func documentsCSVRows(items []domain.Document) [][]string {
	rows := [][]string{{"id", "filename", "kind", "status", "account_id", "row_count", "uploaded_at"}}
	for _, d := range items {
		rows = append(rows, guardCells(
			d.ID, d.Filename, string(d.Kind), string(d.Status), d.AccountID, strconv.Itoa(d.RowCount), csvDay(d.UploadedAt),
		))
	}
	return rows
}

func settingsCSVRows(ds Dataset) [][]string {
	rows := [][]string{
		{"key", "value"},
		guardCells("schema_version", strconv.Itoa(ds.SchemaVersion)),
		guardCells("base_currency", ds.Settings.BaseCurrency),
		guardCells("budget_methodology", string(ds.Settings.BudgetMethodology)),
	}
	for _, code := range slices.Sorted(maps.Keys(ds.Settings.FXRates)) {
		rows = append(rows, guardCells("fx_rate."+code, ds.Settings.FXRates[code].String()))
	}
	return rows
}
