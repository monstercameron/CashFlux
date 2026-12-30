// SPDX-License-Identifier: MIT

package store

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/amountmath"
	"github.com/monstercameron/CashFlux/internal/csvsafe"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txncsv"
)

// The names that banks give their columns, in lower case.
var (
	csvDebit  = []string{"debit", "money out", "paid out", "withdrawal", "withdrawals", "outflow", "out", "spent", "charge", "charges", "debito", "ausgabe"}
	csvCredit = []string{"credit", "money in", "paid in", "deposit", "deposits", "inflow", "in", "received", "credito", "einnahme"}
	csvAmount = []string{"amount", "amt", "value", "total", "betrag", "importe", "montant"}
	csvType   = []string{"type", "transaction type", "txn type", "direction", "dr/cr", "cr/dr", "debit/credit"}
	csvDate   = []string{"date", "posted", "posting date", "post date", "transaction date", "txn date", "trans date", "fecha", "datum", "valuta"}
	csvPayee  = []string{"payee", "merchant", "merchant name", "name", "counterparty"}
	csvDesc   = []string{"desc", "description", "memo", "narrative", "details", "reference"}
)

var errCSVNoAmount = errors.New("amount is required")

// csvTable is a CSV file with a header, and what is known about all of its rows.
type csvTable struct {
	rows []csvRow
	// currency and account are those of a row that names none.
	currency, account string
	units             currency.Units
	// strict files name accounts of the list only.
	strict          bool
	byID, byIDLower map[string]CSVAccount
	ambiguousID     map[string]bool
	activeByName    map[string]CSVAccount
	activeAmbiguous map[string]bool
	archivedByName  map[string]CSVAccount
	archivedAmbig   map[string]bool
	// signed amounts have a minus somewhere, so they have their own signs, and a column named "type" only
	// names the kind of entry: a payment to a card of 500 is money in.
	signed bool
}

// csvRow is one row below the header.
type csvRow struct {
	cells   []string
	columns map[string]int
	// native rows were exported by CashFlux, which guards text that a spreadsheet would take for a formula.
	// Complete ones have the columns of the newest export.
	native, complete bool
}

func newCSVTable(records [][]string, accounts []CSVAccount, units currency.Units) csvTable {
	columns := make(map[string]int, len(records[0]))
	for i, name := range records[0] {
		columns[strings.ToLower(strings.TrimSpace(name))] = i
	}
	t := csvTable{
		rows: make([]csvRow, 0, len(records)-1), units: units, strict: accounts != nil,
		byID: make(map[string]CSVAccount, len(accounts)), byIDLower: make(map[string]CSVAccount, len(accounts)),
		ambiguousID:     map[string]bool{},
		activeByName:    make(map[string]CSVAccount, len(accounts)),
		activeAmbiguous: map[string]bool{},
		archivedByName:  map[string]CSVAccount{},
		archivedAmbig:   map[string]bool{},
	}
	for _, cells := range records[1:] {
		row := csvRow{cells: cells, columns: columns}
		marker := row.trimmed("cashflux_export")
		row.complete = marker == txncsv.Marker
		row.native = row.complete || marker == txncsv.MarkerV1
		t.signed = t.signed || strings.HasPrefix(row.trimmed(csvAmount...), "-")
		t.rows = append(t.rows, row)
	}
	addName := func(names map[string]CSVAccount, ambig map[string]bool, key string, account CSVAccount) {
		if prev, exists := names[key]; exists && prev.ID != account.ID {
			ambig[key] = true
		} else {
			names[key] = account
		}
	}
	for _, account := range accounts {
		t.byID[account.ID] = account
		if key := strings.ToLower(strings.TrimSpace(account.ID)); key != "" {
			addName(t.byIDLower, t.ambiguousID, key, account)
		}
		if key := strings.ToLower(strings.TrimSpace(account.Name)); key != "" {
			if account.Archived {
				addName(t.archivedByName, t.archivedAmbig, key, account)
			} else {
				addName(t.activeByName, t.activeAmbiguous, key, account)
			}
		}
	}
	return t
}

// cell returns what a column holds, and nothing for a row that is too short.
func (r csvRow) cell(column string) string {
	if i, ok := r.columns[column]; ok && i < len(r.cells) {
		return r.cells[i]
	}
	return ""
}

// trimmed returns the first of the columns that says something.
func (r csvRow) trimmed(columns ...string) string {
	for _, column := range columns {
		if value := strings.TrimSpace(r.cell(column)); value != "" {
			return value
		}
	}
	return ""
}

// text is trimmed, but what CashFlux exported comes back exactly as it was.
func (r csvRow) text(columns ...string) string {
	if !r.native {
		return r.trimmed(columns...)
	}
	for _, column := range columns {
		if value := csvsafe.Restore(r.cell(column)); value != "" {
			return value
		}
	}
	return ""
}

// ref returns the id of a record, or the name that a file has instead of it.
func (r csvRow) ref(column string) string { return r.text(column+"_id", column) }

// flag reads a yes or no. An empty one is no.
func (r csvRow) flag(column string) (bool, error) {
	value := r.text(column)
	if value == "" {
		return false, nil
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("invalid %s %q: %w", column, value, err)
	}
	return parsed, nil
}

// decode reads a column of JSON. An empty one leaves target alone.
func (r csvRow) decode(column string, target any) error {
	if r.trimmed(column) == "" {
		return nil
	}
	return json.Unmarshal([]byte(r.text(column)), target)
}

// source keeps what a row says for whoever corrects it.
func (r csvRow) source() CSVSourceRow {
	return CSVSourceRow{Date: r.trimmed("date"), Description: r.text("desc", "payee"), Amount: r.trimmed("amount"),
		Currency: r.trimmed("currency"), Account: r.ref("account")}
}

// transaction reads a row. The error is a sentence for the person who imports the file.
func (t csvTable) transaction(row csvRow) (domain.Transaction, error) {
	var none domain.Transaction
	account, code, err := t.place(row)
	if err != nil {
		return none, err
	}
	amount, err := t.amount(row, t.units.Decimals(code))
	if err != nil {
		return none, err
	}
	var date time.Time
	if written := row.trimmed(csvDate...); written != "" {
		if date, err = dateutil.ParseDate(written); err != nil {
			return none, err
		}
		if date.IsZero() || dateutil.Mistyped(date) {
			return none, fmt.Errorf("date %q is out of range (%d–%d); enter a valid 4-digit year", written, dateutil.FirstYear, dateutil.LastYear)
		}
	}
	cleared := false
	if written := row.trimmed("cleared"); written != "" {
		if cleared, err = strconv.ParseBool(written); err != nil {
			return none, fmt.Errorf("invalid cleared %q", written)
		}
	}
	owners, err := row.owners()
	if err != nil {
		return none, fmt.Errorf("invalid member_ids: %w", err)
	}
	txn := domain.Transaction{
		ID:                row.text("id"),
		AccountID:         account,
		Date:              date,
		CategoryID:        row.ref("category"),
		Amount:            money.New(amount, code),
		TransferAccountID: row.ref("transfer_account"),
		TransferGroupID:   row.ref("transfer_group"),
		Cleared:           cleared,
		Tags:              row.tags(),
		MemberIDs:         owners,
		Source:            row.provenance(),
	}
	txn.Payee, txn.Desc = row.words()
	if row.complete {
		if err := row.rest(&txn); err != nil {
			return none, err
		}
	}
	if txn.ID == "" {
		txn.ID = id.New()
	}
	return txn, nil
}

// place returns the account of a row and the currency that its amount is in.
func (t csvTable) place(row csvRow) (account, code string, err error) {
	if account = row.ref("account"); account == "" {
		account = t.account
	}
	key := strings.ToLower(strings.TrimSpace(account))
	if exact, ok := t.byID[account]; ok {
		account = exact.ID
	} else if t.activeAmbiguous[key] {
		return "", "", fmt.Errorf("multiple accounts are named %q; choose an account ID or rename one", account)
	} else if named, ok := t.activeByName[key]; ok {
		account = named.ID
	} else if t.archivedAmbig[key] {
		return "", "", fmt.Errorf("multiple accounts are named %q; choose an account ID or rename one", account)
	} else if named, ok := t.archivedByName[key]; ok {
		account = named.ID
	} else if !t.ambiguousID[key] && t.byIDLower[key].ID != "" {
		account = t.byIDLower[key].ID
	} else if t.strict && account != "" {
		return "", "", fmt.Errorf("unknown account %q; choose an existing account", account)
	}
	own := t.byID[account].Currency
	code = cmp.Or(row.text("currency"), own, t.currency)
	if code == "" {
		return "", "", errors.New("currency is required (add a currency column or set a base currency)")
	}
	if own != "" && !strings.EqualFold(code, own) {
		return "", "", fmt.Errorf("currency %s does not match account currency %s", code, own)
	}
	return account, code, nil
}

// amount reads a column with the amount, or else one with money out and one with money in (#195).
func (t csvTable) amount(row csvRow, decimals int) (int64, error) {
	if written := row.trimmed(csvAmount...); written != "" {
		amount, err := money.ParseMinor(written, decimals)
		if err != nil {
			return 0, err
		}
		// A column with the direction gives an amount without a sign its sign (#194).
		kind := row.trimmed(csvType...)
		if kind == "" || row.native || t.signed {
			if !money.Keepable(amount) {
				return 0, fmt.Errorf("amount is too large; enter a smaller amount: %w", money.ErrOverflow)
			}
			return amount, nil
		}
		direction, ok := amountmath.DirectionOf(kind)
		if !ok {
			return 0, fmt.Errorf("unrecognized direction/type %q (expected Debit or Credit)", kind)
		}
		if direction == amountmath.Out {
			if amount, err = money.Neg(amount); err != nil {
				return 0, fmt.Errorf("amount is too large; enter a smaller amount: %w", err)
			}
		}
		if !money.Keepable(amount) {
			return 0, fmt.Errorf("amount is too large; enter a smaller amount: %w", money.ErrOverflow)
		}
		return amount, nil
	}
	debit, credit := row.trimmed(csvDebit...), row.trimmed(csvCredit...)
	if debit == "" && credit == "" {
		return 0, errCSVNoAmount
	}
	out, err := unsignedMinor(debit, decimals)
	if err != nil {
		return 0, err
	}
	in, err := unsignedMinor(credit, decimals)
	if err != nil {
		return 0, err
	}
	net, err := money.Sub(in, out)
	if err != nil {
		return 0, fmt.Errorf("amount is too large; enter a smaller amount: %w", err)
	}
	if !money.Keepable(net) {
		return 0, fmt.Errorf("amount is too large; enter a smaller amount: %w", money.ErrOverflow)
	}
	return net, nil
}

// unsignedMinor reads an amount without its sign, and nothing as zero.
func unsignedMinor(written string, decimals int) (int64, error) {
	if written == "" {
		return 0, nil
	}
	amount, err := money.ParseMinor(written, decimals)
	if err != nil {
		return 0, err
	}
	if amount < 0 {
		return money.Neg(amount)
	}
	return amount, nil
}

// words returns the payee and the description. The documented "date,payee,amount,account" shape (C27) has
// no description, but the ledger requires one, so each stands in for the other. In an export of CashFlux an
// empty payee stays empty.
func (r csvRow) words() (payee, desc string) {
	payee, desc = r.text(csvPayee...), r.text(csvDesc...)
	if desc == "" {
		desc = payee
	}
	if payee == "" && !r.native {
		payee = desc
	}
	return payee, desc
}

func (r csvRow) tags() []string {
	var tags []string
	for tag := range strings.SplitSeq(r.text("tags"), ";") {
		if !r.native {
			tag = strings.TrimSpace(tag)
		}
		if tag != "" {
			tags = append(tags, tag)
		}
	}
	return tags
}

// owners returns the members of a row: a list in JSON, or the one member that older files name.
func (r csvRow) owners() ([]string, error) {
	var owners []string
	if r.complete {
		return owners, r.decode("member_ids", &owners)
	}
	if list := r.text("member_ids"); strings.TrimSpace(list) != "" {
		if err := json.Unmarshal([]byte(list), &owners); err != nil {
			return nil, err
		}
		return domain.Transaction{MemberIDs: owners}.Owners(), nil
	}
	if member := r.ref("member"); member != "" {
		return []string{member}, nil
	}
	return nil, nil
}

// provenance keeps a valid source, so that an export comes back as it was, an empty source included. A file
// without such a column comes from somewhere else, and its rows are imported.
func (r csvRow) provenance() domain.TxnSource {
	if s := domain.TxnSource(strings.TrimSpace(r.text("source"))); s.Valid() {
		return s
	}
	if _, ok := r.columns["source"]; !ok {
		return domain.TxnSourceImported
	}
	return ""
}

// rest reads the columns that only the newest export has.
func (r csvRow) rest(tx *domain.Transaction) error {
	for _, column := range []struct {
		name   string
		target any
	}{
		{"splits", &tx.Splits}, {"member_ids", &tx.MemberIDs}, {"tags", &tx.Tags},
		{"attachments", &tx.Attachments}, {"custom", &tx.Custom},
	} {
		if err := r.decode(column.name, column.target); err != nil {
			return fmt.Errorf("invalid %s JSON: %w", column.name, err)
		}
	}
	for _, column := range []struct {
		name   string
		target *bool
	}{{"reviewed", &tx.Reviewed}, {"exclude_from_reports", &tx.ExcludeFromReports}, {"money_back", &tx.MoneyBack}} {
		var err error
		if *column.target, err = r.flag(column.name); err != nil {
			return err
		}
	}
	tx.MemberID = r.text("legacy_member_id")
	tx.SourceDocID = r.text("source_doc_id")
	tx.Note = r.text("note")
	tx.HoldingID = r.text("holding_id")
	tx.GoalID = r.text("goal_id")
	tx.BillAccountID = r.text("bill_account_id")
	tx.SubscriptionName = r.text("subscription_name")
	for _, column := range []struct {
		name   string
		target *time.Time
	}{{"cleared_at", &tx.ClearedAt}, {"balance_checkpoint_at", &tx.BalanceCheckpointAt}} {
		value := r.text(column.name)
		if value == "" {
			continue
		}
		parsed, err := time.Parse(time.RFC3339Nano, value)
		if err != nil {
			return fmt.Errorf("invalid %s %q: %w", column.name, value, err)
		}
		*column.target = parsed
	}
	return nil
}
