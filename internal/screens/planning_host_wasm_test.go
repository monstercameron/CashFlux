// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	planningkernel "github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// The page shows what the kernel answers, and a changed field goes back to it.
func TestPlanningAsksTheKernel(t *testing.T) {
	stubBudgetRowBrowser(t)
	previousCSS := css.SetSink(reportTestCSSSink{})
	defer css.SetSink(previousCSS)
	app := primaryAccountsGoalsApp(t)
	pension := netWorthFixtureAccount("pension", "EUR", 100_000, false)
	pension.Type = domain.TypeRetirement
	for _, account := range []domain.Account{netWorthFixtureAccount("cash", "USD", 100_000, false), pension} {
		if err := app.PutAccount(account); err != nil {
			t.Fatal(err)
		}
	}
	settings := app.Settings()
	settings.BaseCurrency, settings.FXRates = "USD", nil
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	uistate.BumpDataRevision()

	f := render.New(t, render.WithQueuedScheduler())
	defer f.Cleanup()
	f.Render(ui.CreateElement(func() ui.Node {
		return ui.Fragment(ui.CreateElement(planCashTile, "USD"), ui.CreateElement(planPurchaseTile, "USD"), ui.CreateElement(retirementTile, "USD"))
	}))
	f.Stabilize()
	want := func(tag, id, text string) {
		t.Helper()
		if node := byTestID(f, tag, id); node == nil || !strings.Contains(node.Text(), text) {
			t.Fatalf("%s does not say %q: %s", id, text, f.Text())
		}
	}
	want("div", "planning-free", "1,000.00")
	want("p", "plan-retire-unavailable", uistate.T("retire.balancesUnavailable"))

	byTestID(f, "input", "plan-keep").Change("300")
	f.Stabilize()
	want("div", "planning-free", "700.00")
	if got := app.AmountToKeep(); got != money.New(30_000, "USD") {
		t.Fatalf("kept %v", got)
	}

	settings.FXRates = currency.Quotes(map[string]float64{"EUR": 2})
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	uistate.BumpDataRevision()
	f.Stabilize()
	want("p", "plan-retire-basis", "2,000.00")
	want("p", "plan-retire-unset", uistate.T("retire.needsHorizon"))
	byTestID(f, "input", "plan-retire-inflation").Change("0")
	f.Stabilize()
	byTestID(f, "input", "plan-retire-return").Change("10")
	f.Stabilize()
	byTestID(f, "input", "plan-retire-years").Change("1")
	f.Stabilize()
	want("p", "plan-retire-pot", "2,200.00")
}

func TestPlanDraft(t *testing.T) {
	form := emptyPlan()
	form.name, form.months, form.monthly, form.onceAmount, form.onceMonth, form.growth = "Car", "3", "-20.50", "100", "3", "1.25"
	draft, problem := planDraft(form, planFormOf("USD"))
	if problem != "" || !draft.Spends || *draft.Monthly != money.New(2050, "USD") || draft.To.Month() != 5 || *draft.Growth != 125 || draft.Return != nil {
		t.Fatalf("%+v, %q", draft, problem)
	}
	if once := draft.Once; len(once) != 1 || once[0].GoesOut || once[0].Day.Month() != 5 {
		t.Fatalf("%+v", once)
	}
	for name, change := range map[string]func(*planFields){
		"plans.horizonRequired":      func(f *planFields) { f.months = "0" },
		"planning.problem.amount":    func(f *planFields) { f.monthly = "x" },
		"plans.onceMonthRange":       func(f *planFields) { f.onceMonth = "4" },
		"planning.percentUnreadable": func(f *planFields) { f.returns = "x" },
	} {
		wrong := form
		change(&wrong)
		if _, got := planDraft(wrong, planFormOf("USD")); got != name {
			t.Errorf("%q, want %q", got, name)
		}
	}
}

func planFormOf(currency string) planningkernel.PlanForm {
	form := planningkernel.PlanForm{Currency: currency}
	form.From = time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	return form
}
