// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// creditPreparedFixture has a card with $800 of $1,000 and one with €500 of €1,000, at 2 dollars for a
// euro.
func creditPreparedFixture(t *testing.T) (*appstate.App, domain.Account, domain.Account) {
	t.Helper()
	stubBudgetRowBrowser(t)
	previousCSS := css.SetSink(reportTestCSSSink{})
	t.Cleanup(func() { css.SetSink(previousCSS) })
	app := primaryAccountsGoalsApp(t)
	creditRate(t, app, map[string]float64{"EUR": 2})
	usd := domain.Account{ID: "usd-card", Name: "Dollar card", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
		OpeningBalance: money.New(-80_000, "USD"), CreditLimit: money.New(100_000, "USD"), DueDayOfMonth: 15}
	eur := usd
	eur.ID, eur.Name, eur.Currency = "eur-card", "Euro card", "EUR"
	eur.OpeningBalance, eur.CreditLimit = money.New(-50_000, "EUR"), money.New(100_000, "EUR")
	for _, a := range []domain.Account{usd, eur} {
		if err := app.Store().PutAccount(a); err != nil {
			t.Fatal(err)
		}
	}
	return app, usd, eur
}

func creditRate(t *testing.T, app *appstate.App, rates map[string]float64) {
	t.Helper()
	settings := app.Settings()
	settings.BaseCurrency, settings.FXRates = "USD", currency.Quotes(rates)
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	uistate.BumpDataRevision()
}

func creditPreparedWait(t *testing.T, f *render.Fixture, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		f.Stabilize()
		if ready() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("Credit host did not reach expected state: %s", f.Text())
}

// The page and the assistant say the same, in facts and never as a score (#541).
func TestCreditSaysHowMuchIsUsedAndGivesNoScore(t *testing.T) {
	app, usd, eur := creditPreparedFixture(t)
	f := render.New(t, render.WithQueuedScheduler())
	defer f.Cleanup()
	f.Render(ui.CreateElement(CreditScreen))
	answer := func() string {
		if n := byTestID(f, "p", "credit-answer"); n != nil {
			return n.Text()
		}
		return ""
	}
	// $800 and €500 are $1,800 of $3,000. $500 and €200 bring both to 30%, together $900.
	creditPreparedWait(t, f, func() bool { return strings.Contains(answer(), "60%") })
	more := byTestID(f, "div", "credit-more")
	pay := byTestID(f, "p", "credit-card-payment-"+eur.ID)
	if more == nil || !strings.Contains(more.Text(), fmtMoney(money.New(90_000, "USD"))) || pay == nil || !strings.Contains(pay.Text(), fmtMoney(money.New(20_000, "EUR"))) {
		t.Errorf("what brings the cards to 30%% is missing: %s", f.Text())
	}
	context := creditContextString()
	for _, text := range []string{f.Text(), context} {
		if strings.Contains(text, "out of 100") || strings.Contains(text, "/100") || strings.Contains(text, " pts") {
			t.Errorf("a score is back: %s", text)
		}
	}
	if note := byTestID(f, "p", "credit-no-score"); note == nil || note.Text() != uistate.T("credit.noScore") {
		t.Errorf("the page does not say that the score is gone: %s", f.Text())
	}
	for _, want := range []string{"60%", "Dollar card: 80% used", "Euro card: 50% used", fmtMoney(money.New(20_000, "EUR")), "not a credit score"} {
		if !strings.Contains(context, want) {
			t.Errorf("the assistant is not told %q: %s", want, context)
		}
	}

	creditRate(t, app, nil)
	creditPreparedWait(t, f, func() bool { return strings.Contains(answer(), "80%") })
	if more := byTestID(f, "div", "credit-more"); more == nil || !strings.Contains(more.Text(), "EUR") {
		t.Errorf("the card without an exchange rate is not named: %s", f.Text())
	}
	if util := byTestID(f, "span", "credit-card-util-"+usd.ID); util == nil || !strings.Contains(util.Text(), "80%") {
		t.Errorf("the other card lost its figures: %s", f.Text())
	}
}

func TestCreditSummaryOnDebtLeadsToThePage(t *testing.T) {
	creditPreparedFixture(t)
	f := render.New(t)
	defer f.Cleanup()
	f.Render(ui.CreateElement(CreditHealthPanel, CreditHealthPanelProps{Summary: true}))
	if n := byTestID(f, "p", "credit-answer"); n == nil || !strings.Contains(n.Text(), "60%") || byTestID(f, "p", "credit-handoff") == nil {
		t.Errorf("the short form lost its answer: %s", f.Text())
	}
	if byTestID(f, "input", "credit-limit-edit-usd-card") != nil || byTestID(f, "div", "credit-card-usd-card") != nil {
		t.Errorf("the short form shows the whole page: %s", f.Text())
	}
}

func TestCreditLimitDraftKeepsTheAccountAndRejectsAnotherCurrency(t *testing.T) {
	app, usd, eur := creditPreparedFixture(t)
	f := render.New(t, render.WithQueuedScheduler())
	defer f.Cleanup()
	f.Render(ui.CreateElement(CreditScreen))
	creditPreparedWait(t, f, func() bool { return byTestID(f, "input", "credit-limit-edit-"+eur.ID) != nil })
	byTestID(f, "input", "credit-limit-edit-"+eur.ID).Input("1200.25")
	f.Stabilize()
	// Insertion changes row positions; keyed card/editor identity must retain this draft.
	first := usd
	first.ID, first.Name = "aaa-first", "A first card"
	if err := app.Store().PutAccount(first); err != nil {
		t.Fatal(err)
	}
	eur.Name = "Renamed while editing"
	if err := app.Store().PutAccount(eur); err != nil {
		t.Fatal(err)
	}
	uistate.BumpDataRevision()
	creditPreparedWait(t, f, func() bool { return strings.Contains(f.Text(), eur.Name) })
	field := byTestID(f, "input", "credit-limit-edit-"+eur.ID)
	field.Dispatch("onblur", render.Event{})
	creditPreparedWait(t, f, func() bool {
		stored, _, _ := app.Store().GetAccount(eur.ID)
		return stored.CreditLimit == money.New(120025, "EUR")
	})
	stored, found, err := app.Store().GetAccount(eur.ID)
	if err != nil || !found || stored.Name != eur.Name {
		t.Fatalf("limit save overwrote live metadata: %+v %v", stored, err)
	}
	// The same editor's draft cannot silently retarget when the currency changes.
	byTestID(f, "input", "credit-limit-edit-"+eur.ID).Input("1300.00")
	f.Stabilize()
	stored.Currency, stored.OpeningBalance, stored.CreditLimit = "USD", money.Zero("USD"), money.New(90000, "USD")
	if err := app.Store().PutAccount(stored); err != nil {
		t.Fatal(err)
	}
	uistate.BumpDataRevision()
	creditPreparedWait(t, f, func() bool {
		return strings.Contains(byTestID(f, "p", "credit-card-balances-"+eur.ID).Text(), fmtMoney(money.New(90000, "USD")))
	})
	if bound := byTestID(f, "span", "credit-limit-currency-"+eur.ID); bound == nil || bound.Text() != "EUR" {
		t.Fatalf("payment-nudge removal remounted/rebound the EUR draft: %s", f.Text())
	}
	byTestID(f, "input", "credit-limit-edit-"+eur.ID).Dispatch("onblur", render.Event{})
	creditPreparedWait(t, f, func() bool { return byTestID(f, "span", "credit-limit-error-"+eur.ID) != nil })
	after, _, err := app.Store().GetAccount(eur.ID)
	if err != nil || !reflect.DeepEqual(after, stored) {
		t.Fatalf("stale currency draft wrote account: %+v / %+v %v", after, stored, err)
	}
}

func TestCreditProblemIsNoAnswer(t *testing.T) {
	app, _, _ := creditPreparedFixture(t)
	if err := app.Store().Close(); err != nil {
		t.Fatal(err)
	}
	for _, node := range []ui.Node{ui.CreateElement(CreditScreen), ui.CreateElement(CreditHealthPanel, CreditHealthPanelProps{Summary: true})} {
		f := render.New(t)
		f.Render(node)
		if byTestID(f, "section", "credit-problem") == nil || byTestID(f, "p", "credit-answer") != nil || strings.Contains(f.Text(), uistate.T("credit.emptyBody")) {
			t.Errorf("a problem reads like an answer: %s", f.Text())
		}
		f.Cleanup()
	}
	if context := creditContextString(); !strings.Contains(context, "unavailable") || strings.Contains(context, "%") {
		t.Errorf("the assistant is told figures nobody could read: %s", context)
	}
}
