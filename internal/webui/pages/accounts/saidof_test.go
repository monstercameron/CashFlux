// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// An opened account says when somebody last looked at its balance, or that nobody did.
func TestAnAccountSaysWhoLooked(t *testing.T) {
	never := savings()
	never.BalanceAsOf = time.Time{}
	app, api := household(t, checking(), never)
	for id, want := range map[string]string{"checking": "Last confirmed Mar 16.", "savings": "Nobody has confirmed this balance yet."} {
		s := open(t, app, api, "/accounts?open="+id)
		s.WaitFor("the answer about "+id, has(s, want))
	}
}

// The lowest point ahead is said with the payment that leads to it.
func TestTheLowestPointNamesItsPayment(t *testing.T) {
	app, api := household(t, checking())
	kerneltest.Seed(t, app.Fixture, kernel.Recurring, domain.Recurring{ID: "rent", Label: "Rent", AccountID: "checking", Amount: usd(-900_00),
		Cadence: domain.CadenceYearly, NextDue: day(25)})
	s := open(t, app, api, "/accounts?open=checking")
	s.WaitFor("the payment", has(s, "Lowest point ahead: $1,531.18", "after Rent"))
}

// What a goal has set aside in a currency without a rate is shown as it is, and marked.
func TestMoneySetAsideWithoutARate(t *testing.T) {
	app, api := household(t, savings())
	kerneltest.Seed(t, app.Fixture, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", TargetAmount: money.New(500_00, "CHF"), CurrentAmount: money.New(60_00, "CHF"),
		Allocations: []domain.GoalAllocation{{AccountID: "savings", Amount: money.New(60_00, "CHF")}}})
	s := open(t, app, api, "/accounts?open=savings")
	s.WaitFor("the goal", has(s, "Trip", "No exchange rate"))
}

// Only a document that was kept leads to its file.
func TestOnlyAKeptDocumentCanBeOpened(t *testing.T) {
	_, kept := insured(t, 30)
	account := checking()
	account.DocRefs = []domain.AccountDocRef{{ArtifactID: "policy", Label: "Car policy", AttachedAt: noon(2)}}
	app, api := household(t, account)
	lost := open(t, app, api, "/accounts?open=checking")
	lost.WaitFor("the document", has(lost, "Car policy"))
	const link = `[role="dialog"] a[href="/artifacts?open=policy"]`
	if with, without := len(kept.QueryAll(link)), len(lost.QueryAll(link)); with == 0 || without != 0 {
		t.Errorf("a document that is there has %d links, and one that is lost %d", with, without)
	}
}

// A transfer to another currency says what arrives at the saved rate.
func TestATransferSaysWhatArrivesAtTheSavedRate(t *testing.T) {
	euro := asset("euro", "Girokonto", domain.TypeChecking, 0)
	euro.Currency, euro.OpeningBalance = "EUR", money.New(90_00, "EUR")
	app, api := household(t, checking(), euro)
	if _, err := app.Fixture.Do(t.Context(), kernel.Command{Name: "test.rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.25})})
	}}); err != nil {
		t.Fatal(err)
	}
	s := open(t, app, api, "/accounts?open=transfer&account=checking&to=euro")
	enter(s, "Amount", "100")
	s.WaitFor("what arrives", has(s, "At your saved rate €80 arrives."))
	enter(s, "Arrives as", "79")
	s.WaitFor("what somebody says instead", lacks(s, "At your saved rate"))
}

// A card with transactions stays a debt when its kind becomes "Other", though that kind can also be something you own
// and the form no longer asks.
func TestACardThatBecomesSomethingElseStaysADebt(t *testing.T) {
	app, api := household(t, checking(), sapphire())
	spend(t, app, "part", "sapphire", 20_00, 4)
	s := open(t, app, api, "/accounts?edit=sapphire")
	s.Field("Kind").Change(string(domain.TypeOther))
	s.Press("button", "Save changes")
	s.WaitFor("the message", has(s, "Changes saved"))
	if got := stored(t, app, "sapphire"); !got.IsLiability() || got.Type != domain.TypeOther {
		t.Errorf("it became %s, %s", got.Type, got.Class)
	}
}

// Whoever can only look is told once, on the page, and nobody else is.
func TestThePageSaysWhoOnlyLooks(t *testing.T) {
	for role, looks := range map[domain.MemberRole]bool{domain.RoleOwner: false, domain.RoleViewer: true} {
		app, api := household(t, checking())
		app.Identity.Become(role)
		s := open(t, app, api, "/accounts")
		s.WaitFor("the page", has(s, "Everyday Checking"))
		if says := has(s, "You can look at this page, but not change it.")(); says != looks {
			t.Errorf("%s is told so: %v", role, says)
		}
	}
}
