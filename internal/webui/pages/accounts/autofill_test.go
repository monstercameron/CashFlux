// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Browser autofill can populate a field and dispatch only a "change" event without "input".
// Both text fields and amount fields must accept change-only values (and refuse invalid ones).
func TestAutofillChangeOnlyIsAccepted(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/accounts?open=new")
	s.WaitFor("the form", has(s, "How much is in it now?"))

	// Change-only invalid amount must be refused as unreadable, not treated as empty.
	s.Field("Name").Change("Autofilled Checking")
	s.Field("How much is in it now?").Change("not-a-number")
	inDrawer(s, "Add account")
	s.WaitFor("invalid amount refused", has(s, "Type a number"))
	if got := kerneltest.All(t, app.Fixture, kernel.Accounts); len(got) != 0 {
		t.Fatalf("invalid autofilled amount was saved: %+v", got)
	}

	// Change-only valid amount with the change-only name saves the account cleanly.
	s.Field("How much is in it now?").Change("450.25")
	inDrawer(s, "Add account")
	s.WaitFor("account added", has(s, "Account added"))
	all := kerneltest.All(t, app.Fixture, kernel.Accounts)
	if len(all) != 1 || all[0].Name != "Autofilled Checking" || all[0].OpeningBalance.Amount != 450_25 {
		t.Fatalf("stored accounts = %+v, want Autofilled Checking with 45025", all)
	}
}
