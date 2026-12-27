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
	tests := []struct {
		name string
		rows []domain.Transaction
		want bool
	}{
		{"adds up", []domain.Transaction{entry(2, 3, 50)}, true},
		{"changed since", []domain.Transaction{entry(2, 3, 51)}, false},
		{"gone since", nil, false},
		{"what is later, open, a correction or elsewhere", []domain.Transaction{entry(2, 3, 50), entry(16, 16, 7), other, open, correction}, true},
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
