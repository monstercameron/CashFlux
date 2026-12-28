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

// A budget for half a month began on March 16th, and March is looked at in May from its first day. What is
// changed there went to the half before the budget began, so nobody saw it again.
func TestChangesInTheMonthABudgetBegan(t *testing.T) {
	march := date(time.March, 1)
	edit := func(change func(*budgets.Form)) func(*testing.T, budgets.API, kernel.Stamp) error {
		return func(t *testing.T, api budgets.API, _ kernel.Stamp) error {
			f := form(t, api, "food", march)
			if f.Amount.Amount != 10000 {
				t.Errorf("the form has %v", f.Amount)
			}
			change(&f)
			_, err := api.Edit(t.Context(), budgets.Edit{Draft: f.Draft, Stamp: f.Stamp})
			return err
		}
	}
	for name, tt := range map[string]struct {
		do         func(*testing.T, budgets.API, kernel.Stamp) error
		today      time.Time
		march, may int64
	}{
		"raise": {func(t *testing.T, api budgets.API, stamp kernel.Stamp) error {
			_, err := api.Raise(t.Context(), budgets.Raise{ID: "food", Stamp: stamp, Day: march, Amount: usd(3000)})
			return err
		}, time.Time{}, 13000, 10000},
		"raise for good": {func(t *testing.T, api budgets.API, stamp kernel.Stamp) error {
			_, err := api.Raise(t.Context(), budgets.Raise{ID: "food", Stamp: stamp, Day: march, Amount: usd(3000), ForGood: true})
			return err
		}, time.Time{}, 13000, 13000},
		"release": {func(t *testing.T, api budgets.API, stamp kernel.Stamp) error {
			_, err := api.Release(t.Context(), "food", stamp, march)
			return err
		}, date(time.March, 28), 4000, 10000},
		"adjust all": {func(t *testing.T, api budgets.API, stamp kernel.Stamp) error {
			_, err := api.AdjustAll(t.Context(), budgets.Adjustment{Day: march, Hundredths: 1000, Stamps: map[string]kernel.Stamp{"food": stamp}})
			return err
		}, time.Time{}, 11000, 10000},
		"plan": {func(t *testing.T, api budgets.API, stamp kernel.Stamp) error {
			_, err := api.SavePlan(t.Context(), budgets.Plan{Day: march, Changes: []budgets.Change{{ID: "food", Stamp: stamp, Amount: usd(12000)}}})
			return err
		}, time.Time{}, 12000, 12000},
		"edit":   {edit(func(f *budgets.Form) { f.Amount = usd(12000) }), time.Time{}, 12000, 12000},
		"rename": {edit(func(f *budgets.Form) { f.Name = "Groceries" }), time.Time{}, 10000, 10000},
		"period": {edit(func(f *budgets.Form) { f.Period = budgets.Monthly }), time.Time{}, 10000, 10000},
	} {
		t.Run(name, func(t *testing.T) {
			food := limit("food", 10000)
			food.Period, food.EffectiveFrom = domain.PeriodSemimonthly, date(time.March, 16)
			f, api := small(t, food)
			kerneltest.Seed(t, f, kernel.Transactions, spend("1", "food", date(3, 25), 4000))
			if !tt.today.IsZero() {
				f.Clock.Set(tt.today)
			} else {
				f.Clock.Set(date(time.May, 10))
			}
			if err := tt.do(t, api, form(t, api, "food", march).Stamp); err != nil {
				t.Fatal(err)
			}
			if l := line(t, page(t, api, budgets.View{From: march, To: date(time.March, 31)}), "food"); l.Limit.Amount != tt.march {
				t.Errorf("March has %v, want %d", l.Limit, tt.march)
			}
			f.Clock.Set(date(time.May, 10))
			if l := line(t, page(t, api, budgets.View{}), "food"); l.Limit.Amount != tt.may {
				t.Errorf("May has %v, want %d", l.Limit, tt.may)
			}
		})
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
	if got := stored(t, f, "fun-budget"); !reflect.DeepEqual(got.PeriodBoosts, map[string]int64{"2026-03-01": 5000}) || got.CoveredAt.IsZero() {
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

// In the month in which a budget gets another rhythm a period is shorter and has less money. That is neither the amount
// that the budget keeps when it counts one more category, nor what an earlier period can be compared with.
func TestAPeriodCutShortIsNoAmountForGood(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions, spend("january", "dining", date(time.January, 5), 9000), spend("february", "dining", date(time.February, 5), 9000))
	setPeriod(t, api, "dining-budget", budgets.Weekly)
	was := stored(t, f, "dining-budget")
	first := line(t, page(t, api, budgets.View{From: date(time.March, 1), To: date(time.March, 1)}), "dining-budget")
	if whole := was.LimitHistory["2026-03-01"]; first.Base.Amount == was.Limit.Amount && whole == 0 {
		t.Fatalf("the first days of March have the whole amount %v", first.Base)
	}
	if _, err := api.SavePlan(t.Context(), budgets.Plan{Day: first.From, Changes: []budgets.Change{{ID: first.ID, Stamp: first.Stamp, AlsoCountIDs: []string{"travel"}}}}); err != nil {
		t.Fatal(err)
	}
	is := stored(t, f, "dining-budget")
	if !is.TracksCategory("travel") {
		t.Error("the budget does not count the category")
	}
	if !reflect.DeepEqual(is.LimitHistory, was.LimitHistory) || !reflect.DeepEqual(is.PeriodHistory, was.PeriodHistory) || is.Limit != was.Limit {
		t.Errorf("the amounts are %v and %v, want %v and %v", is.Limit, is.LimitHistory, was.Limit, was.LimitHistory)
	}
	why, err := api.Why(t.Context(), "dining-budget", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(why.Earlier) == 0 || why.EarlierAverage != nil {
		t.Errorf("the average of a week is %v, from %+v", why.EarlierAverage, why.Earlier)
	}
}

// What a finished month left can still be moved after a budget got another rhythm in the month that runs.
func TestLeftoverOfTheMonthBeforeAnotherRhythm(t *testing.T) {
	_, api := withLeftover(t, 100000)
	was := leftover(t, api, "")
	setPeriod(t, api, "groceries-budget", budgets.Weekly)
	if is := leftover(t, api, ""); !was.Due || !reflect.DeepEqual(is, was) {
		t.Errorf("February left\n%+v and leaves\n%+v", was, is)
	}
	if _, err := api.SetLeftoverRule(t.Context(), was.Rule); err != nil {
		t.Fatal(err)
	}
	if is := leftover(t, api, ""); !reflect.DeepEqual(is, was) {
		t.Errorf("after the rule was saved February leaves\n%+v, want\n%+v", is, was)
	}
}
