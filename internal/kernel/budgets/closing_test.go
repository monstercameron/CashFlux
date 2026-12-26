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
		Left:      kernel.Total{Amount: usd(5000), Missing: []string{"PLN"}}, Raises: []budgets.BudgetAmount{{ID: "food", Name: "food", Amount: usd(100)}},
		Received: total(300000), Income: total(300000),
	}
	if got := closing(date(2, 14), "ben"); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	all := closing(date(2, 14), "")
	if want := []budgets.BudgetAmount{{ID: "anas", Name: "anas", Amount: usd(50)}, {ID: "food", Name: "food", Amount: usd(100)}}; !slices.Equal(all.Raises, want) || all.Left.Amount != usd(15050) {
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
	kerneltest.Seed(t, f, kernel.Transactions, spend("dec", "food", date(3, 10).AddDate(0, -3, 0), 10000), spend("jan", "bread", date(1, 10), 90000), spend("feb", "food", date(2, 10), 10101),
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
