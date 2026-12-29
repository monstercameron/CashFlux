// SPDX-License-Identifier: MIT

package txncsv

import (
	"bytes"
	"encoding/csv"
	"math"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/csvsafe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

const formula = `=HYPERLINK("x")`

func read(t *testing.T, names Names, txns ...domain.Transaction) []map[string]string {
	t.Helper()
	data, err := Write(txns, names, nil)
	if err != nil {
		t.Fatal(err)
	}
	table, marked := bytes.CutPrefix(data, []byte(csvsafe.Mark))
	if !marked {
		t.Error("the file does not say which letters it has")
	}
	rows, err := csv.NewReader(bytes.NewReader(table)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]string
	for _, row := range rows[1:] {
		cells := map[string]string{}
		for i, name := range rows[0] {
			cells[name] = row[i]
		}
		out = append(out, cells)
	}
	return out
}

func TestWrite(t *testing.T) {
	at := time.Date(2026, 3, 5, 14, 30, 0, 0, time.UTC)
	row := read(t, Names{}, domain.Transaction{ID: "t", AccountID: "a", Date: at, Payee: "Shop", Amount: money.New(-1234, "JPY"),
		Cleared: true, ClearedAt: at, Tags: []string{"x"}, MemberIDs: []string{"ana", "ben"}, TransferAccountID: "b"})[0]
	for name, want := range map[string]string{"id": "t", "date": "2026-03-05", "amount": "-1234", "currency": "JPY", "cleared": "true",
		"cleared_at": "2026-03-05T14:30:00Z", "tags": `["x"]`, "member_id": "ana", "member_ids": `["ana","ben"]`, "splits": "null",
		"cashflux_export": Marker, "balance_checkpoint_at": "", "transfer_account_id": "b"} {
		if row[name] != want {
			t.Errorf("%s: %q, want %q", name, row[name], want)
		}
	}
	if len(row) != len(columns) {
		t.Errorf("%d columns, want %d", len(row), len(columns))
	}
}

// The import refuses 0001-01-01, so a file CashFlux wrote itself must not contain it.
func TestWriteLeavesAMissingDayEmpty(t *testing.T) {
	row := read(t, Names{}, domain.Transaction{ID: "t", Amount: money.New(-450, "USD")})[0]
	if row["date"] != "" {
		t.Errorf("date %q, want nothing", row["date"])
	}
}

// Whatever a person or a bank wrote, a spreadsheet does not run it.
func TestNoFormulas(t *testing.T) {
	text := domain.Transaction{ID: formula, AccountID: formula, Payee: formula, Desc: formula, CategoryID: formula, Amount: money.New(-1, formula),
		TransferAccountID: formula, MemberID: formula, Source: formula, TransferGroupID: formula, SourceDocID: formula, Note: formula,
		HoldingID: formula, GoalID: formula, BillAccountID: formula, SubscriptionName: formula}
	names := map[string]string{formula: formula}
	for name, cell := range read(t, Names{Accounts: names, Categories: names, CategoryPaths: names}, text)[0] {
		if cell == formula {
			t.Errorf("%s holds a formula", name)
		}
		if name == "amount" && cell != "-0.01" {
			t.Errorf("the amount is %q", cell)
		}
	}
}

func TestWriteRefusesWhatJSONCannotHold(t *testing.T) {
	if _, err := Write([]domain.Transaction{{ID: "t", Custom: map[string]any{"odd": math.NaN()}}}, Names{}, nil); err == nil {
		t.Error("no error")
	}
}
