// SPDX-License-Identifier: MIT

package reconcile

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestHolds(t *testing.T) {
	on := func(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }
	entry := func(day, ticked int, amount int64) domain.Transaction {
		return domain.Transaction{AccountID: "a", Date: on(day), Amount: money.New(amount, "USD"), Cleared: true, ClearedAt: on(ticked)}
	}
	account := domain.Account{ID: "a", Currency: "USD", OpeningBalance: money.New(100, "USD")}
	match := domain.Reconciliation{At: on(20), StatementDate: on(15), StatementBalance: money.New(150, "USD")}
	other := entry(3, 3, 999)
	other.AccountID = "b"
	open := entry(3, 3, 999)
	open.Cleared = false
	correction := entry(3, 3, 999)
	correction.BalanceCheckpointAt = on(3)
	euros := entry(3, 3, 999)
	euros.Amount = money.New(999, "EUR")
	tests := []struct {
		name string
		rows []domain.Transaction
		want bool
	}{
		{"adds up", []domain.Transaction{entry(2, 3, 50)}, true},
		{"changed since", []domain.Transaction{entry(2, 3, 51)}, false},
		{"gone since", nil, false},
		{"what is later, open, a correction or elsewhere", []domain.Transaction{entry(2, 3, 50), entry(16, 16, 7), other, open, correction}, true},
		{"in another currency, which no balance counts", []domain.Transaction{entry(2, 3, 50), euros}, true},
		{"ticked after the match", []domain.Transaction{entry(2, 3, 50), entry(4, 25, 7)}, true},
		{"nobody noted when it was ticked", []domain.Transaction{entry(2, 25, 50)}, true},
	}
	for _, test := range tests {
		if got := Holds(account, test.rows, match); got != test.want {
			t.Errorf("%s: %v", test.name, got)
		}
	}
	match.DifferenceMinor = 10
	if !Holds(account, []domain.Transaction{entry(2, 3, 40)}, match) {
		t.Error("the difference that was accepted is not part of it")
	}
	euro := account
	euro.Currency = "EUR"
	if Holds(euro, []domain.Transaction{entry(2, 3, 40)}, match) {
		t.Error("a match in another currency still holds")
	}
}

// One side matched the statement and the other one changed something, or a command did both.
func TestBroken(t *testing.T) {
	on := func(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }
	match := domain.Reconciliation{At: on(20), StatementDate: on(15), StatementBalance: money.New(150, "USD")}
	books := func(matched bool, amounts ...int64) Books {
		out := Books{Account: domain.Account{ID: "a", Currency: "USD", OpeningBalance: money.New(100, "USD")}}
		if matched {
			out.Account.Reconciliations = []domain.Reconciliation{match}
		}
		for _, amount := range amounts {
			out.Rows = append(out.Rows, domain.Transaction{AccountID: "a", Date: on(2), Amount: money.New(amount, "USD"), Cleared: true, ClearedAt: on(3)})
		}
		return out
	}
	kind := books(true, 50)
	kind.Account.Type = domain.TypeSavings
	for name, c := range map[string]struct {
		now    Books
		before []Books
		want   bool
	}{
		"nothing changed":                        {books(true, 50), []Books{books(true, 50)}, false},
		"an entry changed":                       {books(true, 51), []Books{books(true, 50)}, true},
		"it was untrue before":                   {books(true, 51), []Books{books(true, 49)}, false},
		"nobody had it before":                   {books(true, 51), []Books{books(false, 50)}, false},
		"the first side matched, the other paid": {books(true, 50, 7), []Books{books(true, 50), books(false, 50, 7)}, true},
		"the second one matched":                 {books(true, 50, 7), []Books{books(false, 50, 7), books(true, 50)}, true},
		"both matched, and it adds up":           {books(true, 50), []Books{books(true, 50), books(true, 50)}, false},
		"the account is of another kind":         {kind, []Books{books(true, 50)}, true},
		"there was no account":                   {books(true, 51), []Books{{}}, false},
	} {
		if got := Broken(match, c.now, c.before...); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
