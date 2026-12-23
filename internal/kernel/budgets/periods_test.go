// SPDX-License-Identifier: MIT

package budgets_test

import (
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func setPeriod(t *testing.T, api budgets.API, id string, period budgets.Period) {
	t.Helper()
	f := form(t, api, id, time.Time{})
	f.Period = period
	if _, err := api.Edit(t.Context(), budgets.Edit{Draft: f.Draft, Stamp: f.Stamp}); err != nil {
		t.Fatal(err)
	}
}

func savePrefs(t *testing.T, f *kerneltest.Fixture, raw string) {
	t.Helper()
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.prefs", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.SettingValues, "cashflux:prefs", raw)
	}}); err != nil {
		t.Fatal(err)
	}
}

// A budget for a week that was added today is changed to one for another period. Its first day stayed the
// first day of the week, so the new period began before the budget did and had a limit of zero.
func TestABudgetKeepsItsLimitWhenItsPeriodChanges(t *testing.T) {
	for _, period := range []budgets.Period{budgets.Monthly, budgets.TwiceAMonth, budgets.EveryTwoWeeks, budgets.Quarterly, budgets.Yearly} {
		f, api := household(t)
		_, err := api.Add(t.Context(), budgets.Draft{ID: "new", Name: "New", NewCategory: "New", OwnerID: budgets.Shared, Period: budgets.Weekly, Amount: usd(20000)})
		if err != nil {
			t.Fatal(err)
		}
		setPeriod(t, api, "new", period)
		if l := line(t, page(t, api, budgets.View{}), "new"); l.Limit.Amount != 20000 {
			t.Errorf("%s: the limit is %v and the budget begins on %v", period, l.Limit, stored(t, f, "new").EffectiveFrom)
		}
	}
}

func TestCoverUsesEachBudgetsOwnPeriod(t *testing.T) {
	f, api := household(t)
	savePrefs(t, f, `{"weekStart":"monday"}`)
	setPeriod(t, api, "groceries-budget", budgets.Weekly)
	setPeriod(t, api, "fun-budget", budgets.Yearly)
	move := budgets.Move{ToID: "fun-budget", Stamp: stamps(t, api)["fun-budget"], From: map[string]money.Money{"groceries-budget": usd(5000)}}
	if _, err := api.Cover(t.Context(), budgets.Cover{Moves: []budgets.Move{move}}); err != nil {
		t.Fatal(err)
	}
	if got := stored(t, f, "groceries-budget").PeriodBoosts; !reflect.DeepEqual(got, map[string]int64{"2026-03-16": -5000}) {
		t.Errorf("the weekly budget has %v", got)
	}
	if got := stored(t, f, "fun-budget"); !reflect.DeepEqual(got.PeriodBoosts, map[string]int64{"2026-01-01": 5000}) || got.CoveredAt.IsZero() {
		t.Errorf("the yearly budget has %+v", got)
	}
}

func TestStandingCoverSurvivesAChangeOfPeriod(t *testing.T) {
	for _, changed := range []string{"dining-budget", "groceries-budget"} {
		t.Run(changed, func(t *testing.T) {
			f, api := household(t)
			b := stored(t, f, "dining-budget")
			b.RecurringCover = &domain.RecurringCover{AmountMinor: 5000, Sources: []domain.CoverShare{{BudgetID: "groceries-budget", Weight: 1}}}
			kerneltest.Seed(t, f, kernel.Budgets, b)
			if _, err := api.ApplyStandingCovers(t.Context()); err != nil {
				t.Fatal(err)
			}
			setPeriod(t, api, changed, budgets.Weekly)
			if again, err := api.ApplyStandingCovers(t.Context()); err != nil || again.Changed() {
				t.Errorf("the cover was done again: %v", err)
			}
			for id, want := range map[string]int64{"dining-budget": 5000, "groceries-budget": -5000} {
				b, sum := stored(t, f, id), int64(0)
				for _, amount := range b.PeriodBoosts {
					sum += amount
				}
				if sum != want || len(b.PeriodBoosts) != 1 {
					t.Errorf("%s has %v", id, b.PeriodBoosts)
				}
			}
		})
	}
}

func TestStandingCoverOfNothingIsSettled(t *testing.T) {
	f, api := household(t)
	b := stored(t, f, "dining-budget")
	b.RecurringCover = &domain.RecurringCover{Sources: []domain.CoverShare{{BudgetID: "groceries-budget", Weight: 1}}}
	kerneltest.Seed(t, f, kernel.Budgets, b)
	if _, err := api.ApplyStandingCovers(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := stored(t, f, "dining-budget"); got.RecurringCover.LastAppliedPeriod != "2026-03-01" || len(got.PeriodBoosts) != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestAdjustForGoodFromAnEarlierPeriod(t *testing.T) {
	f, api := household(t)
	march := form(t, api, "fun-budget", time.Time{})
	march.Amount = usd(60000)
	if _, err := api.Edit(t.Context(), budgets.Edit{Draft: march.Draft, Stamp: march.Stamp}); err != nil {
		t.Fatal(err)
	}
	adjustment := budgets.Adjustment{Day: date(time.February, 10), Hundredths: 1000, ForGood: true, Stamps: stamps(t, api)}
	if _, err := api.AdjustAll(t.Context(), adjustment); err != nil {
		t.Fatal(err)
	}
	for month, want := range map[time.Month]int64{time.January: 10000, time.February: 11000, time.March: 11000, time.August: 11000} {
		if got := limits(t, f, month)["fun-budget"]; got != want {
			t.Errorf("%s: got %d, want %d", month, got, want)
		}
	}
}

// Amounts that no longer fit are refused, not wrapped around.
func TestAmountsThatDoNotFit(t *testing.T) {
	f, api := household(t)
	b := stored(t, f, "fun-budget")
	b.PeriodBoosts = map[string]int64{"2026-03-01": math.MaxInt64 - 10000}
	kerneltest.Seed(t, f, kernel.Budgets, b)
	before := f.Store.Dump()
	seen := stamps(t, api)
	_, raise := api.Raise(t.Context(), budgets.Raise{ID: "fun-budget", Stamp: seen["fun-budget"], Amount: usd(20000)})
	_, good := api.Raise(t.Context(), budgets.Raise{ID: "fun-budget", Stamp: seen["fun-budget"], Amount: usd(math.MaxInt64), ForGood: true})
	_, cover := api.Cover(t.Context(), budgets.Cover{Moves: []budgets.Move{{ToID: "fun-budget", Stamp: seen["fun-budget"], From: map[string]money.Money{"groceries-budget": usd(20000)}}}})
	for name, err := range map[string]error{"raise": raise, "raise for good": good, "cover": cover} {
		if err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("something was saved")
	}
}

// A reset workspace has an empty entry instead of preferences.
func TestEmptyPreferences(t *testing.T) {
	f, api := household(t)
	savePrefs(t, f, "")
	if _, err := api.Add(t.Context(), draft("travel", 100)); err != nil {
		t.Error(err)
	}
}
