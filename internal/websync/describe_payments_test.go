// SPDX-License-Identifier: MIT

package websync

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// A lost change to several payments names all of them, and not only the first one.
func TestALostChangeToSeveralPaymentsNamesAll(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	ds := store.EmptyDataset()
	ds.Accounts = []domain.Account{{ID: "a", Name: "Checking"}, {ID: "s", Name: "Savings"}}
	ds.Transactions = []domain.Transaction{
		{ID: "t1", Payee: "Market", AccountID: "a", Date: day(3)}, {ID: "t2", Payee: "Bakery", AccountID: "a", Date: day(1)},
		{ID: "t3", Desc: "Cinema", AccountID: "a", Date: day(2)},
		{ID: "out", AccountID: "a", TransferGroupID: "g", Amount: money.New(-1, "USD"), Desc: "To savings", Date: day(4)},
		{ID: "in", AccountID: "s", TransferGroupID: "g", Amount: money.New(1, "USD"), Desc: "To savings", Date: day(4)},
	}
	change := func(table, id string) auditlog.RecordChange {
		return auditlog.RecordChange{Table: table, ID: id, Before: "x", After: "y"}
	}
	gone := auditlog.RecordChange{Table: "transactions", ID: "gone", Before: "x", Record: []byte(`{"id":"gone","payee":"Florist","date":"2026-12-05T00:00:00Z"}`)}
	for _, test := range []struct {
		name, command, action string
		changes               auditlog.Changes
		kind                  string
		payments              []string
	}{
		{"filed", "transactions.change", "updated", auditlog.Changes{change("transactions", "t1"), change("transactions", "t2"), change("transactions", "t3")}, "updated", []string{"Bakery", "Cinema", "Market"}},
		{"deleted, with a goal", "transactions.remove", "deleted", auditlog.Changes{change("goals", "g1"), gone, change("transactions", "t1")}, "deleted", []string{"Market", "Florist"}},
		{"a value goes with them", "rules.apply", "updated", auditlog.Changes{change("appkv", "k"), change("transactions", "t1"), change("transactions", "t2")}, "updated", []string{"Bakery", "Market"}},
		{"one transfer", "transactions.edit", "updated", auditlog.Changes{change("transactions", "in"), change("transactions", "out")}, "updated", nil},
		{"one payment", "transactions.edit", "updated", auditlog.Changes{change("transactions", "t1")}, "updated", nil},
		{"a category", "categories.remove", "deleted", auditlog.Changes{change("categories", "c"), change("transactions", "t1"), change("transactions", "t2")}, "deleted", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := describeDroppedEntry(auditlog.Entry{ID: "e", Command: test.command, Action: test.action, Changes: test.changes}, ds)
			if got.Kind != test.kind || !slices.Equal(got.Payments, test.payments) || got.Count != len(test.payments) {
				t.Errorf("it is told as %+v, want %s of %v", got, test.kind, test.payments)
			}
		})
	}
}
