// SPDX-License-Identifier: MIT

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
)

func TestOnWhichSideOfZeroADebtStands(t *testing.T) {
	for minor, want := range map[int64]accounts.DebtSide{-1: accounts.StillOwed, 0: accounts.NothingOwed, 1: accounts.PaidTooMuch} {
		if got := accounts.DebtSideOf(usd(minor)); got != want {
			t.Errorf("%d: %q, want %q", minor, got, want)
		}
		if got := (accounts.Balance{Debt: true, Now: usd(minor)}).Side(); got != want {
			t.Errorf("a balance of %d: %q, want %q", minor, got, want)
		}
		if got := (accounts.Check{Debt: true, Shown: usd(minor)}).Side(); got != want {
			t.Errorf("a balance to confirm of %d: %q, want %q", minor, got, want)
		}
		if balance, check := (accounts.Balance{Now: usd(minor)}).Side(), (accounts.Check{Shown: usd(minor)}).Side(); balance != "" || check != "" {
			t.Errorf("%d on an account that is no debt: %q and %q", minor, balance, check)
		}
	}
}
