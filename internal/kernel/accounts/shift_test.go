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

// A debt in credit ("in your favor") says so when nobody owes anything on the new side.
func TestADebtInYourFavorShiftsInFavor(t *testing.T) {
	for _, c := range []struct {
		name      string
		from, to  int64
		wantKind  accounts.ShiftKind
		wantMinor int64
	}{
		{"zero to credit", 0, 50_00, accounts.FavorMore, 50_00},
		{"credit to more credit", 20_00, 50_00, accounts.FavorMore, 30_00},
		{"owed to credit", -100_00, 50_00, accounts.FavorMore, 150_00},
		{"credit to less credit", 50_00, 20_00, accounts.FavorLess, 30_00},
		{"credit to zero", 50_00, 0, accounts.FavorLess, 50_00},
		{"credit to owed", 50_00, -100_00, accounts.OwesMore, 150_00},
		{"owed to zero", -100_00, 0, accounts.OwesLess, 100_00},
		{"owed to less owed", -150_00, -100_00, accounts.OwesLess, 50_00},
		{"owed to more owed", -100_00, -150_00, accounts.OwesMore, 50_00},
	} {
		by := usd(c.to - c.from)
		to := usd(c.to)
		want := accounts.Shift{Kind: c.wantKind, Amount: usd(c.wantMinor)}
		if got := (accounts.Balance{Debt: true, Now: usd(c.from), Target: to, Difference: by}).Shift(); got != want {
			t.Errorf("%s (Balance): %+v, want %+v", c.name, got, want)
		}
		if got := (accounts.Reconciliation{Debt: true, Cleared: usd(c.from), Statement: accounts.Statement{Balance: &to}, Difference: by}).Shift(); got != want {
			t.Errorf("%s (Reconciliation): %+v, want %+v", c.name, got, want)
		}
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
