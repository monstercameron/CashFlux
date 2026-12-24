// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	planningkernel "github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// shownAgain draws the tiles once more when Time changes, without anything saying that data changed.
type shownAgain struct{ Time int }

func planTilesAgain(shownAgain) ui.Node {
	return ui.Fragment(planCashTile("USD"), retirementTile("USD"))
}

// planTiles shows a household with a checking account and these retirement accounts, whose work ends
// next year. The function it returns draws the tiles again. Estimates are shown in whole hundreds, so
// the tests use savings of which 7% is exactly that.
func planTiles(t *testing.T, rates map[string]float64, pensions ...domain.Account) (*appstate.App, *render.Fixture, func()) {
	t.Helper()
	stubBudgetRowBrowser(t)
	previousCSS := css.SetSink(reportTestCSSSink{})
	t.Cleanup(func() { css.SetSink(previousCSS) })
	app := primaryAccountsGoalsApp(t)
	for _, account := range append(pensions, netWorthFixtureAccount("cash", "USD", 100_000, false)) {
		if account.ID != "cash" {
			account.Type = domain.TypeRetirement
		}
		if err := app.PutAccount(account); err != nil {
			t.Fatal(err)
		}
	}
	quote(t, app, rates)
	if problem := withPlanning(func(ctx context.Context, api planningkernel.API) error {
		now, err := api.Retirement(ctx, nil)
		if err != nil {
			return err
		}
		next, year, still := now.Saved, now.Today.Year()+1, 0
		next.Year, next.Inflation = &year, &still
		_, err = api.SetRetirement(ctx, next)
		return err
	}); problem != "" {
		t.Fatal(problem)
	}
	f := render.New(t)
	t.Cleanup(f.Cleanup)
	times := 0
	again := func() {
		times++
		f.Rerender(ui.CreateElement(planTilesAgain, shownAgain{Time: times}))
		f.Stabilize()
	}
	again()
	return app, f, again
}

func quote(t *testing.T, app *appstate.App, rates map[string]float64) {
	t.Helper()
	settings := app.Settings()
	settings.BaseCurrency, settings.FXRates = "USD", currency.Quotes(rates)
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
}

func says(t *testing.T, f *render.Fixture, id, text string) {
	t.Helper()
	if node := byTestID(f, "p", id); node == nil || !strings.Contains(node.Text(), text) {
		t.Fatalf("%s does not say %q: %s", id, text, f.Text())
	}
}

func hides(t *testing.T, f *render.Fixture, tag string, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if node := byTestID(f, tag, id); node != nil {
			t.Fatalf("%s still says %q", id, node.Text())
		}
	}
}

// Dollars without the euros beside them would be a wrong sum.
func TestRetirementWithoutARateShowsNoPartOfTheSum(t *testing.T) {
	_, f, _ := planTiles(t, nil, netWorthFixtureAccount("ira", "USD", 50_000, false), netWorthFixtureAccount("sipp", "EUR", 100_000, false))
	says(t, f, "plan-retire-unavailable", uistate.T("retire.balancesUnavailable"))
	says(t, f, "planning-left-out", "EUR")
	hides(t, f, "p", "plan-retire-basis", "plan-retire-pot", "plan-retire-lasts", "plan-retire-fire")
}

// The answer from before is not shown as if it were one of now.
func TestPlanningForgetsItsAnswersWhenTheStoreCloses(t *testing.T) {
	app, f, again := planTiles(t, nil, netWorthFixtureAccount("ira", "USD", 2_000_000, false))
	says(t, f, "plan-retire-pot", "21,400.00") // 7% more
	if byTestID(f, "div", "planning-free") == nil {
		t.Fatalf("no cash at the start: %s", f.Text())
	}
	if err := app.Store().Close(); err != nil {
		t.Fatal(err)
	}
	again()
	says(t, f, "plan-retire-unavailable", "")
	hides(t, f, "p", "plan-retire-basis", "plan-retire-pot")
	hides(t, f, "div", "planning-free")
}

// A changed rate counts the next time the page is drawn, whether or not anything told the page.
func TestRetirementFollowsAChangedRate(t *testing.T) {
	app, f, again := planTiles(t, map[string]float64{"EUR": 2}, netWorthFixtureAccount("sipp", "EUR", 1_000_000, false))
	says(t, f, "plan-retire-basis", "20,000.00")
	says(t, f, "plan-retire-pot", "21,400.00")
	before := uistate.CurrentDataRevision()
	quote(t, app, map[string]float64{"EUR": 3})
	again()
	if after := uistate.CurrentDataRevision(); after != before {
		t.Fatalf("the page was told: %d, then %d", before, after)
	}
	says(t, f, "plan-retire-basis", "30,000.00")
	says(t, f, "plan-retire-pot", "32,100.00")
}

func TestRetirementShowsLikelyRangeNotAPromise(t *testing.T) {
	_, f, again := planTiles(t, nil, netWorthFixtureAccount("ira", "USD", 100_000_000, false))
	if problem := withPlanning(func(ctx context.Context, api planningkernel.API) error {
		now, err := api.Retirement(ctx, nil)
		if err != nil {
			return err
		}
		spent := money.New(4_000_000, "USD")
		next := now.Saved
		next.Spent = &spent
		_, err = api.SetRetirement(ctx, next)
		return err
	}); problem != "" {
		t.Fatal(problem)
	}
	again()
	says(t, f, "plan-retire-range", "not a promise")
}
