// SPDX-License-Identifier: MIT

//go:build js && wasm

package accountpicker

import (
	"testing"

	sh "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
)

// The open panel is portalled to <body>, outside the test fixture; the
// grouped list itself is covered by internal/ui's picker tests and the option
// builder by options_test.go. Here: the trigger shows the selected account.
func TestPickerTriggerShowsSelectedAccount(t *testing.T) {
	f := render.New(t)
	f.Render(sh.Div(Picker(Props{ID: "acct", Label: "Account", Accounts: testAccounts, Selected: "visa", TestID: "acct-picker"})))
	trigger := f.ByID("acct")
	if got := trigger.Text(); got != "Visa" {
		t.Fatalf("trigger = %q, want the selected account name", got)
	}
	if got := trigger.Attr("data-testid"); got != "acct-picker" {
		t.Fatalf("data-testid = %q, want acct-picker", got)
	}
}

func TestPickerShowsPlaceholderAndClearLabel(t *testing.T) {
	f := render.New(t)
	f.Render(sh.Div(Picker(Props{ID: "a1", Label: "Account", Accounts: testAccounts})))
	if got := f.ByID("a1").Text(); got != "Choose an account" {
		t.Fatalf("empty trigger = %q, want the placeholder", got)
	}
	f.Render(sh.Div(Picker(Props{ID: "a2", Label: "Account", Accounts: testAccounts, ClearLabel: "All accounts"})))
	if got := f.ByID("a2").Text(); got != "All accounts" {
		t.Fatalf("cleared trigger = %q, want All accounts", got)
	}
}
