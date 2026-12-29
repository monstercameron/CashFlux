// SPDX-License-Identifier: MIT

package accounts_test

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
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

// Typing a negative balance (such as -$500 copied from a bank) while "You owe" (Owed: true) is
// chosen must be refused with ProblemNegative instead of double-negating into credit.
func TestOwedRefusesNegativeAmount(t *testing.T) {
	f, api := household(t)
	ctx := t.Context()
	before := f.Store.Dump()

	neg := usd(-500_00)
	if _, err := api.PreviewBalance(ctx, "card", accounts.BalanceUpdate{Target: neg, Owed: true}); err == nil {
		t.Fatal("PreviewBalance with Owed=true and negative Target succeeded")
	} else {
		wantProblems(t, err, accounts.ProblemNegative)
	}
	if _, err := api.SetBalance(ctx, "card", accounts.BalanceUpdate{EntryID: "neg-owed", Target: neg, Owed: true}); err == nil {
		t.Fatal("SetBalance with Owed=true and negative Target succeeded")
	} else {
		wantProblems(t, err, accounts.ProblemNegative)
	}
	stmt := accounts.Statement{Balance: &neg, Owed: true, Day: day(5)}
	if _, err := api.Reconciliation(ctx, "card", &stmt); err == nil {
		t.Fatal("Reconciliation with Owed=true and negative Balance succeeded")
	} else {
		wantProblems(t, err, accounts.ProblemNegative)
	}
	if _, err := api.KeepStatement(ctx, "card", stmt); err == nil {
		t.Fatal("KeepStatement with Owed=true and negative Balance succeeded")
	} else {
		wantProblems(t, err, accounts.ProblemNegative)
	}
	if _, err := api.Add(ctx, accounts.Draft{
		ID:      "new-card",
		Details: accountedit.Details{Name: "New Card", Type: domain.TypeCreditCard, Currency: "USD"},
		Start:   &accounts.Start{Amount: neg, Owed: true},
	}); err == nil {
		t.Fatal("Add with Owed=true and negative Start succeeded")
	} else {
		wantProblems(t, err, accounts.ProblemNegative)
	}
	form, err := api.Form(ctx, "card")
	if err != nil {
		t.Fatal(err)
	}
	form.Edit.Start = &accounts.Start{Amount: neg, Owed: true}
	if _, err := api.Edit(ctx, form.Edit); err == nil {
		t.Fatal("Edit with Owed=true and negative Start succeeded")
	} else {
		wantProblems(t, err, accounts.ProblemNegative)
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatal("refused negative Owed commands changed the store")
	}
}
