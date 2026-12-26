// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestAddBudgetFormSingleWhoseAndNoChooseOne(t *testing.T) {
	app, api := household(t)
	// Seed two members and 4 extra rated currencies (5 total) so owner radios and currency <select> render.
	kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "marcus", Name: "Marcus"}, domain.Member{ID: "priya", Name: "Priya"})
	if _, err := app.Fixture.Do(t.Context(), kernel.Command{Name: "test.rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		h, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		h.FXRates = currency.Quotes(map[string]float64{"EUR": 1, "GBP": 1, "CAD": 1, "AUD": 1})
		return kernel.PutSettings(tx, h)
	}}); err != nil {
		t.Fatal(err)
	}

	s := open(t, app, api, "/budgets?open=new")
	s.WaitFor("add form", has(s, "More choices", "Starts again"))
	inDrawer(s, "More choices")
	s.WaitFor("expanded options", has(s, "Everyone’s", "Currency"))

	whoseCount := 0
	for _, el := range s.QueryAll("[role=dialog] h3, [role=dialog] h4, [role=dialog] legend, [role=dialog] p, [role=dialog] span") {
		if strings.TrimSpace(el.Text()) == "Whose" {
			whoseCount++
		}
	}
	if whoseCount != 1 {
		t.Errorf("Whose label/heading count = %d, want 1", whoseCount)
	}

	sels := s.QueryAll("[role=dialog] select")
	if len(sels) != 2 {
		t.Fatalf("select count = %d, want 2 (period and currency)", len(sels))
	}
	for _, opt := range s.QueryAll("[role=dialog] select option") {
		if strings.TrimSpace(opt.Text()) == "Choose one" {
			t.Errorf("select still contains redundant 'Choose one' option")
		}
	}
}

func TestClosingShowsMissingFXAndDistinctMoveLabels(t *testing.T) {
	app, api := household(t)
	spare(t, app)
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{ID: "hair", Name: "Haircuts", CategoryID: "hair", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(4000)},
		domain.Budget{ID: "pln", Name: "Zloty", CategoryID: "food", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: money.New(1000, "PLN")})
	s := open(t, app, api, "/budgets?month=2026-02&open=close")
	s.WaitFor("closing drawer", has(s, "Overspent", "Move all", "PLN"))

	foodBtns := s.QueryAll("[role=dialog] #move-food")
	hairBtns := s.QueryAll("[role=dialog] #move-hair")
	if len(foodBtns) == 0 || len(hairBtns) == 0 {
		t.Fatalf("missing move buttons: food=%d hair=%d", len(foodBtns), len(hairBtns))
	}
	foodAria, _ := foodBtns[0].Attr("aria-label")
	hairAria, _ := hairBtns[0].Attr("aria-label")
	if foodAria != "Move money to Food" {
		t.Errorf("food move aria-label = %q, want %q", foodAria, "Move money to Food")
	}
	if hairAria != "Move money to Haircuts" {
		t.Errorf("hair move aria-label = %q, want %q", hairAria, "Move money to Haircuts")
	}
}

func TestPlanFooterHasNoDuplicateLiveRegion(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets?open=plan&month=2026-04")
	s.WaitFor("plan drawer", has(s, "Save the plan", "Cancel"))
	// RecordAnswer uses aria-live="polite" aria-atomic="true". StickyFooter summary must not duplicate it.
	lives := s.QueryAll("[role=dialog] [aria-live=polite]")
	for _, el := range lives {
		if _, isAnswer := el.Attr("data-answer"); isAnswer {
			continue
		}
		if strings.Contains(el.Text(), "This gives out") {
			t.Errorf("duplicate aria-live=polite summary found outside data-answer: %q", el.Text())
		}
	}
}

func TestDeletedIncomeCategoriesHideRawIDs(t *testing.T) {
	app, api := household(t)
	if _, err := app.Fixture.Do(t.Context(), kernel.Command{Name: "test.prefs", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.SettingValues, "cashflux:prefs", `{"budgetIncomeMode":"categories","budgetIncomeCategoryIds":["secret-deleted-id-1","secret-deleted-id-2"]}`)
	}}); err != nil {
		t.Fatal(err)
	}
	s := open(t, app, api, "/budgets?month=2026-03")
	s.WaitFor("deleted income notice", has(s, "2 income categories you chose are no longer there"))
	if strings.Contains(s.Text(), "secret-deleted-id") {
		t.Errorf("UI leaked raw deleted category IDs: %s", s.Text())
	}
}

func TestSavingsMatchButtonHasDistinctAriaLabel(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets?open=saving")
	s.WaitFor("saving drawer", has(s, "For Emergency fund", "Use $250 for the goal too"))
	found := false
	for _, b := range s.QueryAll("[role=dialog] button") {
		if strings.Contains(b.Text(), "Use $250 for the goal too") {
			aria, _ := b.Attr("aria-label")
			if aria == "Use $250 for Emergency fund (Rainy day)" {
				found = true
			} else {
				t.Errorf("match button aria-label = %q, want %q", aria, "Use $250 for Emergency fund (Rainy day)")
			}
		}
	}
	if !found {
		t.Error("did not find match button in savings drawer")
	}
}
