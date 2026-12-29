// SPDX-License-Identifier: MIT

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
)

// What is owed is below zero, so a debt of which 5.00 more is on record is one of which less is owed.
func TestABalanceDiffersInTheWordsOfAPerson(t *testing.T) {
	for _, c := range []struct {
		by           int64
		owned, owing accounts.ShiftKind
	}{{5_00, accounts.More, accounts.OwesLess}, {-5_00, accounts.Less, accounts.OwesMore}, {0, accounts.NoShift, accounts.NoShift}} {
		size := usd(max(c.by, -c.by))
		for debt, kind := range map[bool]accounts.ShiftKind{false: c.owned, true: c.owing} {
			want := accounts.Shift{Kind: kind, Amount: size}
			for from, got := range map[string]accounts.Shift{
				"a balance":    accounts.Balance{Difference: usd(c.by), Debt: debt}.Shift(),
				"a statement":  accounts.Reconciliation{Difference: usd(c.by), Debt: debt}.Shift(),
				"a correction": accounts.Details{Corrected: usd(c.by), Debt: debt}.Correction(),
			} {
				if got != want {
					t.Errorf("%s, debt %v, %d: %+v, want %+v", from, debt, c.by, got, want)
				}
			}
		}
		if got := (accounts.Details{Change: new(usd(c.by))}).Gain(); got != (accounts.Shift{Kind: c.owned, Amount: size}) {
			t.Errorf("a value that changed by %d: %+v", c.by, got)
		}
	}
	if got := (accounts.Details{}).Gain(); got != (accounts.Shift{Kind: accounts.NoShift, Amount: money.Money{}}) {
		t.Errorf("a value nobody knew before: %+v", got)
	}
}

// The balance and the comparison with a statement both know that an account is a debt.
func TestWhatIsComparedKnowsADebt(t *testing.T) {
	_, api := wealthy(t)
	for id, debt := range map[string]bool{"visa": true, "euro": false} {
		balance, err := api.Balance(t.Context(), id)
		if err != nil || balance.Debt != debt {
			t.Errorf("the balance of %s: debt %v, %v", id, balance.Debt, err)
		}
		match, err := api.Reconciliation(t.Context(), id, nil)
		if err != nil || match.Debt != debt {
			t.Errorf("the statement of %s: debt %v, %v", id, match.Debt, err)
		}
	}
}
