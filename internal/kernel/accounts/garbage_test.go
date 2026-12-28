// SPDX-License-Identifier: MIT

package accounts_test

import (
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// refuses checks that a command says what is wrong, as field=code, and that everything is as it was before.
func refuses(t *testing.T, f *kerneltest.Fixture, name string, want []string, command func() error) {
	t.Helper()
	before := f.Store.Dump()
	if got := problemCodes(t, command()); !reflect.DeepEqual(got, want) {
		t.Errorf("%s: problems = %v, want %v", name, got, want)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("%s: it was refused, and changed something", name)
	}
}

// Somebody chooses a bank for a new account while the other window deletes that bank.
func TestABankThatIsGoneIsRefused(t *testing.T) {
	f, api := household(t)
	draft := wallet()
	draft.InstitutionID = "deleted"
	refuses(t, f, "add", []string{"institution=accounts.problem.bankGone"}, func() error { return dropRec(api.Add(t.Context(), draft)) })

	change := edit(t, api, "savings")
	change.InstitutionID = "deleted"
	refuses(t, f, "edit", []string{"institution=accounts.problem.bankGone"}, func() error { return dropRec(api.Edit(t.Context(), change)) })

	savings := record(t, f, kernel.Accounts, "savings")
	savings.InstitutionID = "deleted" // an earlier version kept it
	kerneltest.Seed(t, f, kernel.Accounts, savings)
	change = edit(t, api, "savings")
	change.Notes = "The blue card"
	if _, err := api.Edit(t.Context(), change); err != nil {
		t.Fatalf("an account from before cannot be edited: %v", err)
	}
	if got := record[domain.Account](t, f, kernel.Accounts, "savings"); got.Notes != "The blue card" {
		t.Errorf("the note is %q", got.Notes)
	}
}

// A balance on a statement that is larger than any amount was kept, and then the form could not be opened again.
func TestAStatementBeyondTheLargestAmountIsRefused(t *testing.T) {
	f, api := household(t)
	ctx := t.Context()
	for name, minor := range map[string]int64{"one more": money.MaxMinor + 1, "one less": -money.MaxMinor - 1, "most": math.MaxInt64, "least": math.MinInt64} {
		s := statement(minor, 18)
		want := []string{"balance=accounts.problem.tooLarge"}
		refuses(t, f, "keep "+name, want, func() error { return dropRec(api.KeepStatement(ctx, "checking", s)) })
		refuses(t, f, "compare "+name, want, func() error { _, err := api.Reconciliation(ctx, "checking", &s); return err })
		refuses(t, f, "adjust "+name, want, func() error {
			return dropRec(api.AdjustToStatement(ctx, "checking", accounts.Adjustment{EntryID: "a", Statement: s}))
		})
		refuses(t, f, "finish "+name, want, func() error {
			_, err := api.FinishReconciliation(ctx, "checking", accounts.Finish{Statement: s})
			return err
		})
	}
	if _, err := api.KeepStatement(ctx, "checking", statement(money.MaxMinor, 18)); err != nil {
		t.Errorf("the largest amount: %v", err)
	}
}

// A browser hands over the year 0202 while somebody still types 2026.
func TestAStatementOfAMistypedYearIsRefused(t *testing.T) {
	f, api := household(t)
	s := statement(0, 18)
	s.Day = time.Date(202, time.March, 1, 0, 0, 0, 0, time.UTC)
	refuses(t, f, "keep", []string{"day=kernel.problem.day"}, func() error { return dropRec(api.KeepStatement(t.Context(), "checking", s)) })
}

// Every group that the page shows can be folded, however the accounts are grouped, and no other.
func TestOnlyAGroupOfThePageIsFolded(t *testing.T) {
	f, api := organised(t)
	ctx := t.Context()
	spare := record(t, f, kernel.Accounts, "spare")
	spare.Institution = "Élan Bank"
	kerneltest.Seed(t, f, kernel.Accounts, spare)
	folded := 0
	for _, by := range []accounts.Grouping{accounts.ByKind, accounts.ByBank, accounts.ByGroup} {
		for _, side := range page(t, api, accounts.View{By: by}).Sides {
			for _, group := range side.Groups {
				if _, err := api.SetFolded(ctx, group.ID, true); err != nil {
					t.Errorf("%s, %q: %v", by, group.ID, err)
				}
				folded++
			}
		}
		for _, side := range page(t, api, accounts.View{By: by}).Sides {
			for _, group := range side.Groups {
				if !group.Folded {
					t.Errorf("%s: %q is not folded", by, group.ID)
				}
			}
		}
	}
	if folded < 8 {
		t.Errorf("only %d groups were tried", folded)
	}
	before := f.Store.Dump()
	for _, id := range []string{"deleted", "own:", "own:gold", "all:cash", "bank:nobody", "bank", " ", "checking"} {
		if _, err := api.SetFolded(ctx, id, true); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a group that is not there left something behind")
	}
}
