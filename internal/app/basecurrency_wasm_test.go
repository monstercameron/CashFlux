// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// baseFixture is a household in dollars that knows what a euro and a pound are worth and expects $4,000
// a month, with the dialogs on screen.
func baseFixture(t *testing.T) (*appstate.App, *render.Fixture, func() *uistate.DialogRequest) {
	t.Helper()
	a, _ := commandUndoFixture(t)
	s := a.Settings()
	s.BaseCurrency, s.FXRates = "USD", currency.Quotes(map[string]float64{"EUR": 1.08, "GBP": 1.27})
	if err := a.PutSettings(s); err != nil {
		t.Fatal(err)
	}
	if err := a.SetSettingKV("cashflux:prefs", `{"monthlyIncomeMinor":400000}`); err != nil {
		t.Fatal(err)
	}
	var dialog state.Atom[*uistate.DialogRequest]
	f := render.New(t)
	t.Cleanup(func() {
		dialog.Set(nil)
		f.Render(Body())
		f.Stabilize()
		f.Cleanup()
	})
	f.Render(uic.CreateElement(func() uic.Node {
		dialog = uistate.UseDialog()
		uistate.UseNotice()
		uistate.UsePrefs()
		return Body(uic.CreateElement(DialogHost))
	}))
	f.Stabilize()
	return a, f, func() *uistate.DialogRequest { f.Stabilize(); return dialog.Get() }
}

// Another main currency shows what it changes, changes nothing until the person agrees, and then
// converts every rate and amount (#619).
func TestAnotherMainCurrencyIsShownAndThenConverts(t *testing.T) {
	a, f, dialog := baseFixture(t)
	ended := 0
	pick := func(code string) { changeBaseCurrency("USD", code, func() { ended++ }) }

	pick("EUR")
	asked := dialog()
	if asked == nil {
		t.Fatal("nobody was asked")
	}
	lines := strings.Join(asked.Lines, "\n")
	for _, want := range []string{"1 GBP: 1.27 USD before, 1.17", "Monthly income: $4,000.00 before, €3,703.70 after"} {
		if !strings.Contains(lines, want) {
			t.Errorf("the list lacks %q:\n%s", want, lines)
		}
		if !strings.Contains(f.Text(), want) {
			t.Errorf("%q is not on screen", want)
		}
	}
	asked.OnResult(false, "")
	if s := a.Settings(); s.BaseCurrency != "USD" || s.FXRates["GBP"].Decimal(12) != "1.27" || ended != 1 {
		t.Fatalf("after No: %s, %v, ended %d times", s.BaseCurrency, s.FXRates, ended)
	}

	pick("EUR")
	dialog().OnResult(true, "")
	f.Stabilize()
	s := a.Settings()
	if s.BaseCurrency != "EUR" || !strings.HasPrefix(s.FXRates["GBP"].Decimal(12), "1.175925") || s.FXRates["USD"].Sign() <= 0 {
		t.Errorf("after Yes: %s, %v", s.BaseCurrency, s.FXRates)
	}
	if got := uistate.CurrentPrefs().MonthlyIncomeMinor; got != 370370 || ended != 2 {
		t.Errorf("the income is %d, ended %d times", got, ended)
	}
}

// Without a rate for the new currency the person is asked for it first.
func TestAMainCurrencyWithoutARateAsksForIt(t *testing.T) {
	a, _, dialog := baseFixture(t)
	ended := false
	changeBaseCurrency("USD", "CAD", func() { ended = true })
	asked := dialog()
	if asked == nil || asked.Kind != uistate.DialogPrompt || a.Settings().BaseCurrency != "USD" {
		t.Fatalf("asked %+v", asked)
	}
	asked.OnResult(true, "0.8")
	if asked = dialog(); asked == nil || asked.Kind != uistate.DialogConfirm || ended {
		t.Fatalf("asked %+v", asked)
	}
	asked.OnResult(true, "")
	if s := a.Settings(); s.BaseCurrency != "CAD" || s.FXRates["USD"].Decimal(12) != "1.25" || !ended {
		t.Errorf("got %s, %v", s.BaseCurrency, s.FXRates)
	}
}

// A rate keeps the day it is of, also one that a service delivered days ago, and a rate that was
// emptied can be brought back (#650).
func TestARateKeepsItsDayAndComesBack(t *testing.T) {
	a, _, _ := baseFixture(t)
	host, err := uistate.Kernel()
	if err != nil {
		t.Fatal(err)
	}
	now, err := host.Settings.Currencies(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	rate := currency.Quotes(map[string]float64{"EUR": 1.0825})["EUR"]
	before := now.Today.AddDate(0, 0, -3)
	saveRate("EUR", rate, before)
	if s := a.Settings(); s.FXRates["EUR"].Decimal(12) != "1.0825" || s.FXUpdatedAt["EUR"].Format(time.DateOnly) != before.Format(time.DateOnly) {
		t.Errorf("got %v of %v, want the day %v", s.FXRates["EUR"], s.FXUpdatedAt["EUR"], before)
	}
	saveRate("EUR", money.Rate{}, time.Time{})
	if _, there := a.Settings().FXRates["EUR"]; there {
		t.Error("the rate is still there")
	}
	if !uistate.UndoOffered() {
		t.Error("nobody can bring it back")
	}
}
