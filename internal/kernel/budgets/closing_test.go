// SPDX-License-Identifier: MIT

package budgets_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestClosing(t *testing.T) {
	anas := limit("anas", 10000)
	anas.OwnerID = "ana"
	f, api := small(t, limit("food", 10000), limit("fun", 5000), limit("rent", 20000), saving("pot", 9000), anas,
		domain.Budget{ID: "paris", Limit: money.New(5000, "EUR")}, domain.Budget{ID: "zloty", Limit: money.New(1, "PLN")})
	abroad := spend("5", "paris", date(2, 3), 5200)
	abroad.AccountID, abroad.Amount = "euros", money.New(-5200, "EUR")
	kerneltest.Seed(t, f, kernel.Transactions, spend("1", "food", date(2, 2), 10300), spend("2", "fun", date(2, 2), 5700), spend("3", "rent", date(2, 2), 15000), abroad)
	seen := stamps(t, api)
	for id, amount := range map[string]int64{"food": 100, "anas": 50} {
		if _, err := api.Raise(t.Context(), budgets.Raise{ID: id, Stamp: seen[id], Day: date(2, 5), Amount: usd(amount)}); err != nil {
			t.Fatal(err)
		}
	}
	closing := func(day time.Time, member string) budgets.Closing {
		t.Helper()
		got, err := api.Closing(t.Context(), day, member)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	want := budgets.Closing{
		Month: date(2, 1), Next: date(3, 1), Ended: true,
		Over:      []budgets.BudgetAmount{{ID: "fun", Name: "fun", Amount: usd(700)}, {ID: "paris", Name: "paris", Amount: money.New(200, "EUR")}, {ID: "food", Name: "food", Amount: usd(200)}},
		OverTotal: kernel.Total{Amount: usd(1300), Missing: []string{"PLN"}}, // $7 + $2 + EUR 2 (at 2:1 rate = $4)
		NetLeft:   kernel.Total{Amount: usd(3700), Missing: []string{"PLN"}},
		Left:      kernel.Total{Amount: usd(3700), Missing: []string{"PLN"}}, Raises: []budgets.BudgetAmount{{ID: "food", Name: "food", Amount: usd(100)}},
		Stays: total(0), Pooled: total(0), Goes: kernel.Total{Amount: usd(3600), Missing: []string{"PLN"}}, Added: total(100), Uncovered: kernel.Total{Amount: usd(0), Missing: []string{"PLN"}}, // $50 of rent less the $13; the $1 for food came from nowhere.
		Received: total(0), Income: total(0), // Nothing came in for Ben, and the plan for the income is everybody's.
	}
	if got := closing(date(2, 14), "ben"); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	all := closing(date(2, 14), "")
	if want := []budgets.BudgetAmount{{ID: "anas", Name: "anas", Amount: usd(50)}, {ID: "food", Name: "food", Amount: usd(100)}}; !slices.Equal(all.Raises, want) || all.Left.Amount != usd(13750) || all.Received.Amount != usd(300000) || all.Income.Amount != usd(300000) {
		t.Errorf("everyone: %+v", all)
	}
	if _, err := api.CopyRaises(t.Context(), date(2, 14), []string{"food"}); err != nil {
		t.Fatal(err)
	}
	if got := closing(date(2, 14), ""); len(got.Raises) != 1 || got.Raises[0].ID != "anas" {
		t.Errorf("raises left to repeat: %+v", got.Raises)
	}
	if got := closing(time.Time{}, "ben"); got.Ended || !got.Month.Equal(date(3, 1)) || len(got.Raises) != 1 {
		t.Errorf("the month that runs: %+v", got)
	}
}

// The end of February offered the raises of the weeks and halves with 1 February, and of a quarter that ran until April. It offers
// those of the last week and of the second half, which the next ones can repeat, and none of the quarter.
func TestClosingRepeatsTheRaisesOfTheLastPeriods(t *testing.T) {
	var all []domain.Budget
	for i, period := range []domain.Period{domain.PeriodWeekly, domain.PeriodSemimonthly, domain.PeriodQuarterly} {
		b := limit([]string{"food", "fun", "rent"}[i], 10000)
		b.Period = period
		all = append(all, b)
	}
	_, api := small(t, all...)
	for amount, day := range map[int64]time.Time{100: date(2, 1), 200: date(2, 22)} {
		for id, stamp := range stamps(t, api) {
			if id == "rent" && amount == 200 {
				continue
			}
			if _, err := api.Raise(t.Context(), budgets.Raise{ID: id, Stamp: stamp, Day: day, Amount: usd(amount)}); err != nil {
				t.Fatal(err)
			}
		}
	}
	want := []budgets.BudgetAmount{{ID: "food", Name: "food", Amount: usd(200)}, {ID: "fun", Name: "fun", Amount: usd(200)}}
	for _, left := range [][]budgets.BudgetAmount{want, nil} {
		got, err := api.Closing(t.Context(), date(2, 1), "")
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got.Raises, left) {
			t.Errorf("raises %+v, want %+v", got.Raises, left)
		}
		if _, err := api.CopyRaises(t.Context(), date(2, 1), []string{"food", "fun", "rent"}); err != nil {
			t.Fatal(err)
		}
	}
}

// What a budget that carries over has left stays in it. Only the rest is for the income of the next month or for a
// goal, and among envelopes there is no rest.
func TestClosingKnowsWhatStaysInTheBudgets(t *testing.T) {
	carries := limit("fun", 5000)
	carries.Rollover = true
	f, api := small(t, limit("food", 10000), carries)
	kerneltest.Seed(t, f, kernel.Transactions, spend("1", "food", date(3, 2), 4000), spend("2", "fun", date(3, 2), 1000))
	for method, want := range map[budgets.Method][2]int64{budgets.Simple: {9000, 6000}, budgets.Envelope: {15000, 0}} { // $50 of February is in Fun.
		if _, err := api.SetMethod(t.Context(), method); err != nil {
			t.Fatal(err)
		}
		got, err := api.Closing(t.Context(), date(3, 14), "")
		if err != nil {
			t.Fatal(err)
		}
		if got.Stays.Amount != usd(want[0]) || got.Goes.Amount != usd(want[1]) || got.Left.Amount != usd(15000) {
			t.Errorf("%s: %v stays and %v goes of %v", method, got.Stays.Amount, got.Goes.Amount, got.Left.Amount)
		}
	}
}

func TestAdjustPreview(t *testing.T) {
	f, api := small(t, limit("food", 10000), limit("fun", 5001), domain.Budget{ID: "zloty", Limit: money.New(100, "PLN")})
	preview := func(a budgets.Adjustment) budgets.AdjustPreview {
		t.Helper()
		got, err := api.AdjustPreview(t.Context(), a)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	ask := budgets.Adjustment{Hundredths: 500, ForGood: true}
	got := preview(ask)
	before, after := usd(15001), usd(15751)
	want := budgets.AdjustPreview{
		Changes: []budgets.AmountChange{
			{ID: "food", Name: "food", Period: budgets.Monthly, Before: usd(10000), After: usd(10500)}, {ID: "fun", Name: "fun", Period: budgets.Monthly, Before: usd(5001), After: usd(5251)},
		},
		Before: &before, After: &after, Stamps: got.Stamps,
	}
	if want.Changes = append(want.Changes, budgets.AmountChange{ID: "zloty", Name: "zloty", Period: budgets.Monthly, Before: money.New(100, "PLN"), After: money.New(105, "PLN")}); !reflect.DeepEqual(got.Changes, want.Changes) || got.Before != nil {
		t.Errorf("got %+v", got)
	}
	ask.Stamps = got.Stamps
	if _, err := api.AdjustAll(t.Context(), ask); err != nil {
		t.Errorf("the stamps of the preview: %v", err)
	}
	for id, amount := range limits(t, f, time.March) {
		if i := slices.IndexFunc(got.Changes, func(c budgets.AmountChange) bool { return c.ID == id }); got.Changes[i].After.Amount != amount {
			t.Errorf("%s is %d, the preview said %v", id, amount, got.Changes[i].After)
		}
	}
	_, api = small(t, limit("food", 10000), limit("fun", 5001))
	if got = preview(budgets.Adjustment{Hundredths: 500}); !reflect.DeepEqual(got.Before, &before) || !reflect.DeepEqual(got.After, &after) || len(got.Stamps) != 2 {
		t.Errorf("one currency: %+v", got)
	}
	if _, err := api.AdjustPreview(t.Context(), budgets.Adjustment{}); !slices.Equal(codes(err), []string{budgets.ProblemPercent}) {
		t.Errorf("nothing to change: %v", err)
	}
}

func TestChoices(t *testing.T) {
	f, api := small(t, limit("food", 10000))
	tagged := spend("1", "food", date(3, 2), 100)
	tagged.Tags = []string{"work", "trip"}
	kerneltest.Seed(t, f, kernel.Transactions, tagged)
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "car", Name: "Car", TargetAmount: usd(100)}, domain.Goal{ID: "old", Name: "Old", TargetAmount: usd(100), Archived: true},
		domain.Goal{ID: "walk", Name: "Walk", Kind: domain.GoalKindHabit})
	got, err := api.Choices(t.Context())
	want := budgets.Choices{
		Categories: []budgets.CategoryChoice{{ID: "salary", Name: "Salary", SavingOnly: true}, {ID: "food", Name: "food"}},
		Tags:       []string{"trip", "work"}, Members: []budgets.Choice{{ID: "ana", Name: "Ana"}, {ID: "ben", Name: "Ben"}},
		Goals: []budgets.Choice{{ID: "car", Name: "Car"}}, Currencies: []string{"USD", "EUR"}, Fields: []customfields.Def{},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v, %v\nwant %+v", got, err, want)
	}
}

func TestUsual(t *testing.T) {
	f, api := small(t, limit("food", 10000), limit("fun", 100))
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "bread", Name: "Bread", ParentID: "food", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Transactions, spend("dec", "food", date(3, 1).AddDate(0, -3, 0), 10000), spend("jan", "bread", date(1, 10), 90000), spend("feb", "food", date(2, 10), 10101),
		spend("now", "food", date(3, 10), 777700), spend("w1", "fun", date(3, 10), 300), spend("w2", "fun", date(3, 3), 100))
	for name, tt := range map[string]struct {
		ask  budgets.UsualAsk
		want *money.Money
	}{
		"without the spike":    {budgets.UsualAsk{CategoryIDs: []string{"food"}, Period: budgets.Monthly}, ptr(usd(10051))},
		"for a month ahead":    {budgets.UsualAsk{CategoryIDs: []string{"food"}, Period: budgets.Monthly, Day: date(5, 1)}, ptr(usd(10051))},
		"in another currency":  {budgets.UsualAsk{CategoryIDs: []string{"food"}, Period: budgets.Monthly, Currency: "EUR"}, ptr(money.New(5026, "EUR"))},
		"two weeks":            {budgets.UsualAsk{CategoryIDs: []string{"fun"}, Period: budgets.Weekly}, ptr(usd(200))},
		"nothing spent":        {budgets.UsualAsk{CategoryIDs: []string{"salary"}, Period: budgets.Monthly}, nil},
		"no rate":              {budgets.UsualAsk{CategoryIDs: []string{"food"}, Period: budgets.Monthly, Currency: "PLN"}, nil},
		"somebody else's only": {budgets.UsualAsk{CategoryIDs: []string{"food"}, Period: budgets.Monthly, OwnerID: "ana"}, nil},
	} {
		if got, err := api.Usual(t.Context(), tt.ask); err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: got %v, %v, want %v", name, got, err, tt.want)
		}
	}
	// A month in which the records began says nothing: without the first of December only January and February count,
	// and in January, when only half of December is on record, nothing is known.
	kerneltest.Seed(t, f, kernel.Transactions, spend("dec", "food", date(3, 1).AddDate(0, -3, 9), 10000))
	for day, want := range map[time.Time]*money.Money{date(3, 18): ptr(usd(50051)), date(1, 18): nil} {
		if got, err := api.Usual(t.Context(), budgets.UsualAsk{CategoryIDs: []string{"food"}, Period: budgets.Monthly, Day: day}); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("records from the middle of December, on %v: got %v, %v, want %v", day, got, err, want)
		}
	}
	if _, err := api.Usual(t.Context(), budgets.UsualAsk{Period: "never"}); !slices.Equal(codes(err), []string{budgets.ProblemPeriod}) {
		t.Errorf("an unknown period: %v", err)
	}
}

func ptr[T any](v T) *T { return &v }

func TestEverydaySpendingStands(t *testing.T) {
	f, api := small(t, limit("food", 10000))
	if _, err := api.SetMethod(t.Context(), budgets.Flex); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Transactions, spend("1", "food", date(3, 2), 8000))
	for _, tt := range []struct {
		amount, by int64
		percent    int
		want       budgets.Standing
	}{{0, 0, 0, budgets.Unknown}, {7000, 1000, 114, budgets.OverLimit}, {8000, 0, 100, budgets.UsedUp}, {10000, 0, 80, budgets.NearlyUsed}, {10127, 0, 78, budgets.Fine}} {
		if _, err := api.SetFlexAmount(t.Context(), budgets.FlexAmount{Amount: usd(tt.amount), ForGood: true}); err != nil {
			t.Fatal(err)
		}
		pool := page(t, api, budgets.View{}).Pool
		if pool.Standing != tt.want || pool.By.Amount != tt.by || pool.Percent != tt.percent || pool.Day != 18 || pool.Days != 31 || pool.Elapsed != 58 || pool.DaysLeft != 13 {
			t.Errorf("%d: %+v", tt.amount, pool)
		}
	}
	year, err := api.Year(t.Context(), 2026, "")
	if err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Transactions, spend("2", "food", date(3, 3), 2500))
	if year.Months[2].By != usd(0) {
		t.Errorf("a month inside its plan: %+v", year.Months[2])
	}
	if year, err = api.Year(t.Context(), 2026, ""); err != nil || year.Months[2].By != usd(500) || year.Budgets[0].Months[2].By != usd(500) {
		t.Errorf("a month over its plan: %+v, %v", year.Months[2], err)
	}
}

// Report R7-specialist-15-4: Closing a month must evaluate every period of a
// weekly, biweekly, or semimonthly budget that ends in the month, using
// StatusLeft so transfer-paid bills are deducted too. What one week is over is
// taken off what the others have left.
func TestClosingCountsEveryPeriodEndingInMonth(t *testing.T) {
	runCase := func(t *testing.T, period domain.Period, payAnchor string, spendDay time.Time, closeDay time.Time, wantOver, wantLeft int64) {
		t.Helper()
		b := limit("food", 10000)
		b.Period = period
		f, api := small(t, b)
		if payAnchor != "" {
			savePrefs(t, f, `{"payCycleAnchor":"`+payAnchor+`"}`)
		}
		kerneltest.Seed(t, f, kernel.Transactions, spend("s1", "food", spendDay, 30000))
		got, err := api.Closing(t.Context(), closeDay, "")
		if err != nil {
			t.Fatal(err)
		}
		if got.OverTotal.Amount != usd(wantOver) || got.Left.Amount != usd(wantLeft) {
			t.Errorf("%s spent $300 on %s (closing %s): Over=%v Left=%v, want %v / %v",
				period, spendDay.Format(time.DateOnly), closeDay.Format("2006-01"),
				got.OverTotal.Amount, got.Left.Amount, usd(wantOver), usd(wantLeft))
		}
		if wantOver > 0 {
			if len(got.Over) != 1 || got.Over[0].ID != "food" || got.Over[0].Amount != usd(wantOver) {
				t.Errorf("%s Over list = %+v, want single food entry of %d", period, got.Over, wantOver)
			}
		} else if len(got.Over) != 0 {
			t.Errorf("%s Over list = %+v, want empty", period, got.Over)
		}
	}

	feb := date(time.February, 15)
	mar := date(time.March, 15)

	// Specialist-15 report table for February 2026 ($100 limit, $300 spent):
	t.Run("monthly Feb 3", func(t *testing.T) { runCase(t, domain.PeriodMonthly, "", date(time.February, 3), feb, 20000, 0) })
	t.Run("monthly Feb 10", func(t *testing.T) { runCase(t, domain.PeriodMonthly, "", date(time.February, 10), feb, 20000, 0) })
	t.Run("monthly Feb 27", func(t *testing.T) { runCase(t, domain.PeriodMonthly, "", date(time.February, 27), feb, 20000, 0) })

	// Weekly (default Sunday start): 4 weeks end in Feb 2026 ([Feb 1..8), [8..15), [15..22), [22..Mar 1)).
	t.Run("weekly Feb 3", func(t *testing.T) { runCase(t, domain.PeriodWeekly, "", date(time.February, 3), feb, 20000, 10000) })
	t.Run("weekly Feb 10", func(t *testing.T) { runCase(t, domain.PeriodWeekly, "", date(time.February, 10), feb, 20000, 10000) })
	t.Run("weekly Feb 27", func(t *testing.T) { runCase(t, domain.PeriodWeekly, "", date(time.February, 27), feb, 20000, 10000) })

	// Biweekly (default Sunday grid: [Jan 25..Feb 8) and [Feb 8..Feb 22) end in Feb; [Feb 22..Mar 8) ends in Mar).
	t.Run("biweekly default Feb 3", func(t *testing.T) { runCase(t, domain.PeriodBiweekly, "", date(time.February, 3), feb, 20000, 0) })
	t.Run("biweekly default Feb 10", func(t *testing.T) { runCase(t, domain.PeriodBiweekly, "", date(time.February, 10), feb, 20000, 0) })
	t.Run("biweekly default Feb 27 closes in March", func(t *testing.T) {
		runCase(t, domain.PeriodBiweekly, "", date(time.February, 27), feb, 0, 20000)
		runCase(t, domain.PeriodBiweekly, "", date(time.February, 27), mar, 20000, 0)
	})

	// Biweekly anchored on Feb 1: [Feb 1..15) and [Feb 15..Mar 1) both end in Feb.
	t.Run("biweekly anchored Feb 3", func(t *testing.T) {
		runCase(t, domain.PeriodBiweekly, "2026-02-01", date(time.February, 3), feb, 20000, 0)
	})
	t.Run("biweekly anchored Feb 10", func(t *testing.T) {
		runCase(t, domain.PeriodBiweekly, "2026-02-01", date(time.February, 10), feb, 20000, 0)
	})
	t.Run("biweekly anchored Feb 27", func(t *testing.T) {
		runCase(t, domain.PeriodBiweekly, "2026-02-01", date(time.February, 27), feb, 20000, 0)
	})

	// Semimonthly: [Feb 1..16) and [Feb 16..Mar 1) both end in Feb.
	t.Run("semimonthly Feb 3", func(t *testing.T) {
		runCase(t, domain.PeriodSemimonthly, "", date(time.February, 3), feb, 20000, 0)
	})
	t.Run("semimonthly Feb 27", func(t *testing.T) {
		runCase(t, domain.PeriodSemimonthly, "", date(time.February, 27), feb, 20000, 0)
	})

	// Two overspent weeks in the same budget combine into one Over entry.
	t.Run("weekly overspent in two weeks combines into one Over entry", func(t *testing.T) {
		b := limit("food", 10000)
		b.Period = domain.PeriodWeekly
		f, api := small(t, b)
		kerneltest.Seed(t, f, kernel.Transactions,
			spend("w1", "food", date(time.February, 3), 15000),
			spend("w2", "food", date(time.February, 10), 30000),
		)
		got, err := api.Closing(t.Context(), feb, "")
		if err != nil {
			t.Fatal(err)
		}
		if got.OverTotal.Amount != usd(25000) || got.Left.Amount != usd(0) {
			t.Errorf("Over=%v Left=%v, want $250 / $0", got.OverTotal.Amount, got.Left.Amount)
		}
		if len(got.Over) != 1 || got.Over[0].Amount != usd(25000) {
			t.Errorf("Over list = %+v, want single $250 entry", got.Over)
		}
	})
}
