// SPDX-License-Identifier: MIT

package accounts_test

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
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
