// SPDX-License-Identifier: MIT

package store

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/tiles"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func TestExportAllCSVWritesEveryTableWithFormulaGuardAndDeterminism(t *testing.T) {
	day := time.Date(2026, time.October, 15, 0, 0, 0, 0, time.UTC)
	ds := Dataset{
		SchemaVersion: SchemaVersion,
		Settings: Settings{
			BaseCurrency:      "USD",
			BudgetMethodology: "zero-based",
			FXRates:           map[string]money.Rate{"EUR": mustRate(t, "1.08")},
		},
		Members:    []domain.Member{{ID: "m1", Name: "Alex", Role: domain.RoleOwner}},
		Accounts:   []domain.Account{{ID: "a1", Name: "=SUM(A1:A2)", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: money.New(1234_56, "USD")}},
		Categories: []domain.Category{{ID: "c1", Name: "Food", Kind: domain.KindExpense}, {ID: "c2", Name: "Groceries", Kind: domain.KindExpense, ParentID: "c1"}},
		Transactions: []domain.Transaction{{
			ID: "t1", AccountID: "a1", Date: day, Payee: "+1+1", Desc: "Market", CategoryID: "c2",
			Amount: money.New(-45_25, "USD"),
		}},
		Budgets:          []domain.Budget{{ID: "b1", Name: "Food", CategoryID: "c1", Period: domain.PeriodMonthly, Limit: money.New(600_00, "USD")}},
		Goals:            []domain.Goal{{ID: "g1", Name: "Emergency", TargetAmount: money.New(5000_00, "USD"), CurrentAmount: money.New(1000_00, "USD")}},
		Recurring:        []domain.Recurring{{ID: "r1", Label: "Rent", Amount: money.New(-1500_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: day}},
		BalanceSnapshots: []domain.BalanceSnapshot{{ID: "s1", AccountID: "a1", BalanceMinor: 1234_56, Currency: "USD", AsOf: day}},
		Tasks:            []domain.Task{{ID: "tk1", Title: "Review bills", Status: domain.StatusOpen, Due: day}},
		Rules:            []rules.Rule{{ID: "rl1", Match: "market", SetCategoryID: "c2"}},
		Institutions:     []domain.Institution{{ID: "i1", Name: "First Credit Union"}},
	}

	raw1, err := ExportAllCSV(ds)
	if err != nil {
		t.Fatalf("ExportAllCSV failed: %v", err)
	}
	raw2, err := ExportAllCSV(ds)
	if err != nil {
		t.Fatalf("second ExportAllCSV failed: %v", err)
	}
	if !bytes.Equal(raw1, raw2) {
		t.Fatal("ExportAllCSV is not deterministic")
	}

	zr, err := zip.NewReader(bytes.NewReader(raw1), int64(len(raw1)))
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	files := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read %s: %v", f.Name, err)
		}
		files[f.Name] = b
	}
	for _, want := range []string{
		"README.txt", "accounts.csv", "categories.csv", "transactions.csv", "txn_links.csv", "budgets.csv",
		"goals.csv", "recurring.csv", "balance_snapshots.csv", "holdings.csv", "realized_sales.csv",
		"tasks.csv", "members.csv", "events.csv", "rules.csv", "institutions.csv",
		"shared_expenses.csv", "settlements.csv", "earmarks.csv", "documents.csv",
		"custom_pages.csv", "placements.csv", "tiles.csv", "custom_figures.csv", "formulas.csv", "workflows.csv",
		"artifacts.csv", "payee_aliases.csv", "account_groups.csv", "debt_payment_links.csv",
		"custom_fields.csv", "plans.csv", "settings.csv",
	} {
		if _, ok := files[want]; !ok {
			t.Errorf("missing %s in ZIP archive", want)
		}
	}

	// Formula guard on account name ("=SUM(A1:A2)") and transaction payee ("+1+1").
	acctRows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(files["accounts.csv"], []byte{0xef, 0xbb, 0xbf}))).ReadAll()
	if err != nil || len(acctRows) != 2 {
		t.Fatalf("accounts.csv rows=%d err=%v", len(acctRows), err)
	}
	if acctRows[1][1] != "'=SUM(A1:A2)" {
		t.Errorf("account formula cell = %q, want \"'=SUM(A1:A2)\"", acctRows[1][1])
	}
	if acctRows[1][5] != "1234.56" {
		t.Errorf("account opening_balance = %q, want 1234.56", acctRows[1][5])
	}
	// Transactions CSV includes category path ("Food / Groceries") and formula guard.
	txnText := string(files["transactions.csv"])
	if !strings.Contains(txnText, "Food / Groceries") || !strings.Contains(txnText, "'+1+1") {
		t.Errorf("transactions.csv missing category path or formula guard: %s", txnText)
	}
	// Settings CSV includes base currency and FX rate.
	if !strings.Contains(string(files["settings.csv"]), "fx_rate.EUR") {
		t.Errorf("settings.csv missing fx_rate.EUR: %s", string(files["settings.csv"]))
	}
}

func TestExportAllCSVAccountsMetadataAndTxnLinks(t *testing.T) {
	ds := Dataset{
		SchemaVersion: SchemaVersion,
		Settings:      Settings{BaseCurrency: "USD"},
		Accounts: []domain.Account{
			{
				ID: "a-chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset,
				Currency: "USD", OpeningBalance: money.New(1000_00, "USD"),
			},
			{
				ID: "a-loan", Name: "Auto Loan", Type: domain.TypeLoan, Class: domain.ClassLiability,
				Currency: "USD", OpeningBalance: money.New(-18000_00, "USD"),
				InterestRateAPR: domain.APR(5.25), TermMonths: 60,
			},
			{
				ID: "a-promo", Name: "Promo Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
				Currency: "USD", OpeningBalance: money.New(500_00, "USD"),
				LiabilitySign: domain.LiabilityPositiveOwed, InterestRateAPR: domain.APR(0),
			},
		},
		TxnLinks: []domain.TxnLink{
			{ID: "lnk-3", Kind: domain.TxnLinkEventTxn, TxnIDs: []string{"t9"}, EventID: "ev-trip"},
			{ID: "lnk-1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"t1", "t2"}},
			{ID: "lnk-2", Kind: domain.TxnLinkOrderGroup, TxnIDs: []string{"t3", "t4", "t5"}},
		},
	}

	files := readExportZIP(t, ds)

	readme := string(files["README.txt"])
	if !strings.Contains(readme, "spreadsheet extract") || !strings.Contains(readme, ".cfbak") {
		t.Errorf("README.txt missing extract/backup note:\n%s", readme)
	}

	acctRows := readCSVFile(t, files["accounts.csv"])
	if got := acctRows[0][17:]; strings.Join(got, ",") != "sign_convention,interest_rate_apr,term_months" {
		t.Fatalf("accounts.csv trailing headers = %v", got)
	}
	wantAccts := [][]string{
		{"", "", ""},
		{"negative_owed", "5.25", "60"},
		{"positive_owed", "0", ""},
	}
	for i, want := range wantAccts {
		if got := acctRows[i+1][17:]; strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("account row %d metadata = %v, want %v", i+1, got, want)
		}
	}

	linkRows := readCSVFile(t, files["txn_links.csv"])
	wantLinks := [][]string{
		{"id", "kind", "txn_ids", "event_id"},
		{"lnk-1", "refund-pair", "t1;t2", ""},
		{"lnk-2", "order-group", "t3;t4;t5", ""},
		{"lnk-3", "event-member", "t9", "ev-trip"},
	}
	if len(linkRows) != len(wantLinks) {
		t.Fatalf("txn_links.csv rows = %d, want %d: %v", len(linkRows), len(wantLinks), linkRows)
	}
	for i, want := range wantLinks {
		if strings.Join(linkRows[i], "|") != strings.Join(want, "|") {
			t.Errorf("txn_links.csv row %d = %v, want %v", i, linkRows[i], want)
		}
	}
}

func TestExportAllCSVFormulaInjectionEdgeCases(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{name: "leading_space_equals", in: "  =SUM(A1:A2)", want: "'  =SUM(A1:A2)"},
		{name: "bom_equals", in: "\ufeff=1+1", want: "'\ufeff=1+1"},
		{name: "cr_before_formula", in: "memo\r=1+1", want: "'memo\r=1+1"},
		{name: "lf_before_formula", in: "memo\n=1+1", want: "'memo\n=1+1"},
		{name: "crlf_space_plus", in: "memo\r\n  +1+1", want: "'memo\n  +1+1"},
		{name: "leading_plus", in: "+cmd|' /C calc'!A0", want: "'+cmd|' /C calc'!A0"},
		{name: "leading_minus_expr", in: "-1+1", want: "'-1+1"},
		{name: "leading_at", in: "@SUM(1+1)", want: "'@SUM(1+1)"},
		{name: "leading_tab", in: "\t=1+1", want: "'\t=1+1"},
		{name: "plain_multiline", in: "line1\nline2", want: "line1\nline2"},
	}
	var accts []domain.Account
	for i, tc := range cases {
		accts = append(accts, domain.Account{
			ID: "a" + string(rune('a'+i)), Name: tc.name, Notes: tc.in,
			Type: domain.TypeChecking, Class: domain.ClassAsset,
			Currency: "USD", OpeningBalance: money.New(-45_25, "USD"),
		})
	}
	ds := Dataset{
		SchemaVersion: SchemaVersion,
		Settings:      Settings{BaseCurrency: "USD"},
		Accounts:      accts,
	}

	files := readExportZIP(t, ds)
	rows := readCSVFile(t, files["accounts.csv"])
	if len(rows) != len(cases)+1 {
		t.Fatalf("accounts.csv rows = %d, want %d", len(rows), len(cases)+1)
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := rows[i+1][16]; got != tc.want {
				t.Errorf("notes = %q, want %q", got, tc.want)
			}
			if got := rows[i+1][5]; got != "-45.25" {
				t.Errorf("opening_balance = %q, want unescaped -45.25", got)
			}
		})
	}
}

func readExportZIP(t *testing.T, ds Dataset) map[string][]byte {
	t.Helper()
	raw, err := ExportAllCSV(ds)
	if err != nil {
		t.Fatalf("ExportAllCSV: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	files := make(map[string][]byte, len(zr.File))
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read %s: %v", f.Name, err)
		}
		files[f.Name] = b
	}
	return files
}

func readCSVFile(t *testing.T, raw []byte) [][]string {
	t.Helper()
	rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf}))).ReadAll()
	if err != nil {
		t.Fatalf("read csv: %v", err)
	}
	return rows
}

func mustRate(t *testing.T, s string) money.Rate {
	t.Helper()
	r, err := money.ParseRate(s)
	if err != nil {
		t.Fatalf("ParseRate(%q): %v", s, err)
	}
	return r
}

func TestExportAllCSVExactInventoryAndStudioTables(t *testing.T) {
	ds := syntheticFullCSVDataset(t, time.Date(2026, time.November, 5, 0, 0, 0, 0, time.UTC))
	raw1, err := ExportAllCSV(ds)
	if err != nil {
		t.Fatalf("ExportAllCSV: %v", err)
	}
	raw2, err := ExportAllCSV(ds)
	if err != nil {
		t.Fatalf("second ExportAllCSV: %v", err)
	}
	if !bytes.Equal(raw1, raw2) {
		t.Fatal("ExportAllCSV is not deterministic for extra tables")
	}

	files := readExportZIP(t, ds)
	wantFiles := expectedCSVInventory()
	gotFiles := slices.Sorted(maps.Keys(files))
	if !slices.Equal(gotFiles, wantFiles) {
		t.Fatalf("ZIP inventory mismatch\ngot:  %v\nwant: %v", gotFiles, wantFiles)
	}
	assertReadmeInventory(t, files)
	assertExtraCSVTables(t, files)
}

func mustTileRecord(t *testing.T, tile tiles.Tile) domain.Placement {
	t.Helper()
	rec, err := tile.Record()
	if err != nil {
		t.Fatalf("tiles.Tile(%q).Record(): %v", tile.ID, err)
	}
	return rec
}

func syntheticFullCSVDataset(t *testing.T, day time.Time) Dataset {
	t.Helper()
	return Dataset{
		SchemaVersion: SchemaVersion,
		Settings:      Settings{BaseCurrency: "USD"},
		CustomPages: []domain.CustomPage{
			{ID: "cp-2", Name: "Second", Slug: "second", Order: 2},
			{ID: "cp-1", Name: "=SUM(1,2)", Slug: "overview", Icon: "home", Order: 1, Hidden: true, Opening: "Hi {{net_worth}}", Former: []string{"old-1", "old-2"}, CreatedAt: day},
		},
		Placements: []domain.Placement{
			{SchemaVersion: 1, ID: "pl-2", Surface: "dashboard", Spec: domain.WidgetSpec{ID: "w-2", Kind: domain.KindText, Title: "Note"}, Layout: dashlayout.Item{ColSpan: 1, RowSpan: 1}},
			{SchemaVersion: 1, ID: "pl-1", Surface: "page:overview", Spec: domain.WidgetSpec{ID: "w-1", Kind: domain.KindKPI, Title: "+Title"}, Layout: dashlayout.Item{ColSpan: 2, RowSpan: 1, Importance: 3}, Hidden: true, SourceLibKey: "lib-kpi", LibLink: "link-1"},
			mustTileRecord(t, tiles.Tile{
				ID:    "st-2",
				Title: "Daily Room",
				Kind:  tiles.Figure,
				Width: tiles.Half,
				Lines: []tiles.Line{{Formula: "safe_to_spend / days_left"}},
			}),
			mustTileRecord(t, tiles.Tile{
				ID:    "st-1",
				Title: "=Cash Tile",
				Kind:  tiles.Note,
				Width: tiles.Small,
				Text:  "=Check cash",
			}),
		},
		Molecules: []domain.Molecule{
			{Name: "savings_rate", Title: "Savings Rate", Formula: "saved / income", Shown: "percent", Doc: "Monthly ratio"},
			{Name: "custom_net", Title: "=Net", Formula: "assets - liabilities", Replaced: "net_worth"},
		},
		Formulas: []domain.Formula{
			{ID: "f-2", Name: "Runway", Expr: "cash / burn", Enabled: false},
			{ID: "f-1", Name: "=Margin", Expr: "(income - spend) / income", Enabled: true},
		},
		Workflows: []workflow.Workflow{
			{ID: "wf-2", Name: "Manual Check", Trigger: workflow.Trigger{Kind: workflow.TriggerManual}},
			{ID: "wf-1", Name: "+Auto Flag", Enabled: true, Trigger: workflow.Trigger{Kind: workflow.TriggerScheduled, Cadence: domain.CadenceMonthly, NextRun: day, Day: 5, Since: day}, Condition: "spend > 100", Actions: []workflow.Action{{Kind: workflow.ActionNotify, Message: "Heads up"}}},
		},
		Artifacts: []domain.Artifact{
			{ID: "ar-2", Name: "data.csv", Kind: "csv", MIME: "text/csv", Size: 12, Digest: "sha256:bbb", File: "data.csv", Columns: []string{"a", "b"}, Rows: [][]string{{"1", "2"}, {"3", "4"}}, CreatedAt: day},
			{ID: "ar-1", Name: "@logo.png", Kind: "image", MIME: "image/png", Size: 18, Bytes: []byte("SECRET_BINARY_DATA"), Digest: "sha256:aaa", File: "logo.png", BlobRef: &domain.BlobRef{Hash: "hash-1"}, CreatedAt: day},
		},
		PayeeAliases: []domain.PayeeAlias{
			{ID: "pa-2", RawPayee: "SQ *COFFEE", Display: "Corner Coffee"},
			{ID: "pa-1", RawPayee: "=BADPAYEE", Display: "Good Name", History: []domain.PayeeAliasRename{{Display: "Old Name", At: day}}, CreatedAt: day},
		},
		AccountGroups: []domain.AccountGroup{
			{ID: "ag-2", Name: "Property", AccountIDs: []string{"a-home"}, Order: 2},
			{ID: "ag-1", Name: "-Liquid", AccountIDs: []string{"a-1", "a-2"}, Order: 1, VarName: "liquid_cash"},
		},
		DebtPaymentLinks: []domain.DebtPaymentLink{
			{ID: "dp-2", TransactionIDs: []string{"t2"}, DebtAccountID: "a-card", Currency: "USD", PrincipalMinor: 250_00, Method: domain.DebtPaymentCard, Source: domain.DebtPaymentConfirmed, CreatedRevision: 2},
			{ID: "dp-1", TransactionIDs: []string{"t1", "t1b"}, DebtAccountID: "a-loan", Currency: "USD", PrincipalMinor: 300_00, InterestMinor: 40_00, FeesMinor: 5_00, EscrowMinor: 100_00, Estimated: true, Method: domain.DebtPaymentAmortized, Source: domain.DebtPaymentRule, CreatedRevision: 7, CreatedAt: day},
		},
		CustomFields: []customfields.Def{
			{ID: "cf-2", EntityType: "account", Key: "tier", Label: "Tier", Type: customfields.TypeSelect, Options: []string{"gold", "silver"}, Order: 2},
			{ID: "cf-1", EntityType: "transaction", Key: "project", Label: "=Project", Type: customfields.TypeText, Required: true, Order: 1},
		},
		Plans: []domain.Plan{
			{ID: "pn-2", Name: "Flat", HorizonMonths: 12, StartBalance: 1000_00},
			{ID: "pn-1", Name: "+Retire", HorizonMonths: 24, StartBalance: 5000_00, From: day, Household: true, AnnualReturnPct: 6.5, Items: []domain.PlanItem{{ID: "pi-1", Label: "Save", Kind: domain.PlanItemRecurring, Amount: 500_00}}},
		},
	}
}

func expectedCSVInventory() []string {
	list := []string{
		"README.txt", "account_groups.csv", "accounts.csv", "artifacts.csv",
		"balance_snapshots.csv", "budgets.csv", "categories.csv", "custom_fields.csv",
		"custom_figures.csv", "custom_pages.csv", "debt_payment_links.csv", "documents.csv", "earmarks.csv",
		"events.csv", "formulas.csv", "goals.csv", "holdings.csv", "institutions.csv",
		"members.csv", "payee_aliases.csv", "placements.csv", "plans.csv",
		"realized_sales.csv", "recurring.csv", "rules.csv", "settings.csv",
		"settlements.csv", "shared_expenses.csv", "tasks.csv", "tiles.csv",
		"transactions.csv", "txn_links.csv", "workflows.csv",
	}
	slices.Sort(list)
	return list
}

func assertReadmeInventory(t *testing.T, files map[string][]byte) {
	t.Helper()
	readme := string(files["README.txt"])
	for _, want := range []string{"spreadsheet extract", "Binary attachments are not included", "cannot be restored directly", ".cfbak"} {
		if !strings.Contains(readme, want) {
			t.Errorf("README.txt missing %q:\n%s", want, readme)
		}
	}
	listed := map[string]int{}
	for line := range strings.SplitSeq(readme, "\n") {
		if !strings.HasPrefix(line, "- ") || !strings.HasSuffix(line, " rows") {
			continue
		}
		name, rest, ok := strings.Cut(strings.TrimPrefix(line, "- "), ": ")
		if !ok {
			t.Fatalf("malformed README inventory line: %q", line)
		}
		n, err := strconv.Atoi(strings.TrimSuffix(rest, " rows"))
		if err != nil {
			t.Fatalf("bad row count in README line %q: %v", line, err)
		}
		listed[name] = n
	}
	csvCount := 0
	for name, data := range files {
		if name == "README.txt" {
			continue
		}
		csvCount++
		gotRows := len(readCSVFile(t, data)) - 1
		wantRows, ok := listed[name]
		if !ok {
			t.Errorf("%s is missing from README.txt", name)
			continue
		}
		if gotRows != wantRows {
			t.Errorf("%s row count mismatch: README says %d, CSV has %d", name, wantRows, gotRows)
		}
	}
	if len(listed) != csvCount {
		t.Errorf("README lists %d CSV files, ZIP has %d", len(listed), csvCount)
	}
}

func assertExtraCSVTables(t *testing.T, files map[string][]byte) {
	t.Helper()
	checks := []struct {
		file    string
		wantLen int
		want    []string
	}{
		{"custom_pages.csv", 3, []string{"cp-1", "'=SUM(1,2)", "overview", "home", "1", "true", "Hi {{net_worth}}", "old-1;old-2", "0", "0", "2026-11-05"}},
		{"placements.csv", 5, []string{"pl-1", "page:overview", "w-1", "kpi", "'+Title", "2", "1", "3", "true", "lib-kpi", "link-1", "1"}},
		{"tiles.csv", 3, []string{"st-1", "'=Cash Tile", "note", "1", "", "'=Check cash"}},
		{"custom_figures.csv", 3, []string{"custom_net", "'=Net", "assets - liabilities", "", "net_worth", ""}},
		{"formulas.csv", 3, []string{"f-1", "'=Margin", "(income - spend) / income", "true"}},
		{"workflows.csv", 3, []string{"wf-1", "'+Auto Flag", "true", "scheduled", "monthly", "2026-11-05", "5", "2026-11-05", "spend > 100", "1"}},
		{"artifacts.csv", 3, []string{"ar-1", "'@logo.png", "image", "image/png", "18", "sha256:aaa", "logo.png", "", "0", "hash-1", "2026-11-05"}},
		{"payee_aliases.csv", 3, []string{"pa-1", "'=BADPAYEE", "Good Name", "1", "2026-11-05"}},
		{"account_groups.csv", 3, []string{"ag-1", "'-Liquid", "a-1;a-2", "1", "liquid_cash"}},
		{"debt_payment_links.csv", 3, []string{"dp-1", "t1;t1b", "a-loan", "USD", "300.00", "40.00", "5.00", "100.00", "true", "amortization_estimate", "rule", "7", "2026-11-05"}},
		{"custom_fields.csv", 3, []string{"cf-1", "transaction", "project", "'=Project", "text", "", "true", "1"}},
		{"plans.csv", 3, []string{"pn-1", "'+Retire", "24", "5000.00", "USD", "2026-11-05", "true", "6.5", "1"}},
	}
	for _, tc := range checks {
		rows := readCSVFile(t, files[tc.file])
		if len(rows) != tc.wantLen {
			t.Fatalf("%s rows = %d, want %d", tc.file, len(rows), tc.wantLen)
		}
		got := rows[1][:len(tc.want)]
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s first row = %v, want %v", tc.file, got, tc.want)
		}
	}
	tileRows := readCSVFile(t, files["tiles.csv"])
	wantSecondTile := []string{"st-2", "Daily Room", "figure", "2", "safe_to_spend / days_left", ""}
	if got := tileRows[2][:len(wantSecondTile)]; !slices.Equal(got, wantSecondTile) {
		t.Errorf("tiles.csv second row = %v, want %v", got, wantSecondTile)
	}
	if strings.Contains(string(files["artifacts.csv"]), "SECRET_BINARY_DATA") ||
		strings.Contains(string(files["artifacts.csv"]), "U0VDUkVUX0JJTkFSWV9EQVRB") {
		t.Fatal("artifacts.csv leaked raw or base64 artifact bytes")
	}
}
