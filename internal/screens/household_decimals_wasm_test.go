// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// TestHouseholdDecimalsRoundTripAcrossCurrencies verifies that currency.Decimals
// follows the open household's TwoDecimals via FollowUnits (as wired in
// internal/app/app.go:144), so opening an account edit form, saving without
// changes, reading typedBalance, copying a draft, and computing amountStep keep
// exact minor units for JPY (0), legacy KRW (2), KWD (3), and USD (2).
func TestHouseholdDecimalsRoundTripAcrossCurrencies(t *testing.T) {
	cases := []struct {
		name     string
		code     string
		units    currency.Units
		amount   int64
		wantText string
		wantStep string
		wantDec  int
	}{
		{name: "yen", code: "JPY", amount: 5000, wantText: "5000", wantStep: "1", wantDec: 0},
		{name: "won with two decimals", code: "KRW", units: currency.Units{"KRW"}, amount: 10000, wantText: "100.00", wantStep: "0.01", wantDec: 2},
		{name: "dinar", code: "KWD", amount: 12345, wantText: "12.345", wantStep: "0.001", wantDec: 3},
		{name: "dollar", code: "USD", amount: 1234, wantText: "12.34", wantStep: "0.01", wantDec: 2},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := widgetBuilderHostApp(t)
			prev := currency.Shown()
			t.Cleanup(func() { currency.Show(prev) })
			app.Store().FollowUnits(func(u currency.Units) { currency.Show(u) })

			if err := app.Store().PutSettings(store.Settings{BaseCurrency: "USD", TwoDecimals: tc.units}); err != nil {
				t.Fatalf("PutSettings: %v", err)
			}
			if got := currency.Decimals(tc.code); got != tc.wantDec {
				t.Fatalf("currency.Decimals(%s) = %d, want %d", tc.code, got, tc.wantDec)
			}
			if got := amountStep(tc.code); got != tc.wantStep {
				t.Fatalf("amountStep(%s) = %q, want %q", tc.code, got, tc.wantStep)
			}

			acctID := "acct-" + tc.code
			acct := domain.Account{
				ID: acctID, Name: tc.name, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				Currency: tc.code, Class: domain.ClassLiability, Type: domain.TypeCreditCard,
				OpeningBalance: money.New(tc.amount, tc.code),
				CreditLimit:    money.New(tc.amount, tc.code),
				MinPayment:     money.New(tc.amount, tc.code),
			}
			if err := app.PutAccount(acct); err != nil {
				t.Fatalf("PutAccount: %v", err)
			}

			// copiedDraft (accountaddform.go:115) formats credit limit and min payment with household decimals.
			copied := copiedDraft(newAccountDraft("USD", string(domain.TypeCreditCard)), acct, "USD", "Copy")
			if copied.CreditLimit != tc.wantText || copied.MinPayment != tc.wantText {
				t.Fatalf("copiedDraft formatted limit=%q min=%q, want %q", copied.CreditLimit, copied.MinPayment, tc.wantText)
			}

			// typedBalance (accounts_tiles.go:1560) parses with household decimals.
			bal, _, ok, dayOK := typedBalance(tc.wantText, "", tc.code)
			if !ok || !dayOK || bal.Amount != tc.amount || bal.Currency != tc.code {
				t.Fatalf("typedBalance(%q, %s) = (%+v, ok=%v, dayOK=%v), want %d %s", tc.wantText, tc.code, bal, ok, dayOK, tc.amount, tc.code)
			}

			// Open account edit form, save without changes, and confirm minor units are unchanged.
			f := render.New(t, render.WithQueuedScheduler())
			defer f.Cleanup()
			f.Render(ui.CreateElement(AccountEditForm, AccountEditFormProps{
				AccountID: acctID,
				Mode:      uistate.AcctEditModeEdit,
				OnDone:    func() {},
			}))

			balID := accountFieldInputID("acct-edit-"+acctID, accountedit.FieldOpening)
			balInput := f.ByID(balID)
			if balInput == nil {
				t.Fatalf("opening balance input %s not found", balID)
			}
			if got := balInput.Attr("data-cf-value"); got != tc.wantText {
				t.Fatalf("opening balance shown = %q, want %q", got, tc.wantText)
			}

			form := f.AllByTag("form")
			if len(form) == 0 {
				t.Fatal("account edit form not found")
			}
			form[0].Dispatch("onsubmit", render.Event{})

			var after *domain.Account
			for _, a := range app.Accounts() {
				if a.ID == acctID {
					cp := a
					after = &cp
					break
				}
			}
			if after == nil {
				t.Fatalf("account %s missing after save", acctID)
			}
			if after.OpeningBalance.Amount != tc.amount {
				t.Fatalf("after save OpeningBalance = %d %s, want %d %s", after.OpeningBalance.Amount, tc.code, tc.amount, tc.code)
			}
			if after.CreditLimit.Amount != tc.amount || after.MinPayment.Amount != tc.amount {
				t.Fatalf("after save CreditLimit=%+v MinPayment=%+v, want %d %s", after.CreditLimit, after.MinPayment, tc.amount, tc.code)
			}
		})
	}
}
