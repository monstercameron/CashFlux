// SPDX-License-Identifier: MIT

package planning

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Rent of $4,500 is due once, on April 1, and $1,000 is spent today.
func TestAhead(t *testing.T) {
	rent := item("rent", -450000, day(4, 1))
	rent.Cadence = domain.CadenceYearly
	saved := func(id string, minor int64) domain.Goal {
		return domain.Goal{ID: id, Name: "The " + id, TargetAmount: usd(900000), CurrentAmount: usd(0), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
			Allocations: []domain.GoalAllocation{{AccountID: "chk", Amount: usd(minor)}}}
	}
	for name, c := range map[string]struct {
		opening, keep int64
		goals         []domain.Goal
		price         string
		want          *Touched
		state         PurchaseState
	}{
		"nothing":        {opening: 900000, price: "1000", state: PurchaseFits},
		"to the cent":    {opening: 550000, price: "1000", state: PurchaseFits},
		"a bill":         {opening: 500000, price: "1000", state: PurchaseFits, want: &Touched{Kind: TouchedBill, Name: "The rent", Day: day(4, 1), Short: usd(50000)}},
		"short already":  {opening: 400000, price: "1000", state: PurchaseFits, want: &Touched{Kind: TouchedBill, Name: "The rent", Day: day(4, 1), Short: usd(150000), Already: true}},
		"amount to keep": {opening: 600000, keep: 100000, price: "1000", state: PurchaseFits, want: &Touched{Kind: TouchedKeep, Day: day(4, 1), Short: usd(50000)}},
		"a goal":         {opening: 600000, keep: 5000, goals: []domain.Goal{saved("car", 120000)}, price: "1000", state: PurchaseFits, want: &Touched{Kind: TouchedGoal, Name: "The car", Day: day(4, 1), Short: usd(70000)}},
		"two goals":      {opening: 600000, goals: []domain.Goal{saved("car", 60000), saved("trip", 60000)}, price: "1000", state: PurchaseFits, want: &Touched{Kind: TouchedGoal, Day: day(4, 1), Short: usd(70000)}},
		"today":          {opening: 900000, goals: []domain.Goal{saved("car", 600000)}, price: "4000", state: PurchaseNotNow, want: &Touched{Kind: TouchedGoal, Name: "The car", Day: day(3, 18), Short: usd(100000), Already: true}},
		"all there is":   {opening: 600000, price: "7000", state: PurchaseNotNow, want: &Touched{Kind: TouchedCash, Day: day(3, 18), Short: usd(100000)}},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := setup(t, account("chk", domain.TypeChecking, usd(c.opening)))
			kerneltest.Seed(t, f, kernel.Recurring, rent)
			kerneltest.Seed(t, f, kernel.Goals, c.goals...)
			if c.keep > 0 {
				keep(t, f, c.keep)
			}
			got := must(api.Purchase(t.Context(), PurchaseTry{Price: c.price}))(t)
			a := got.Ahead
			if got.State != c.state || a == nil || !equal(a.Touches, c.want) {
				t.Fatalf("%s, %+v", got.State, a)
			}
			cash := must(api.Cash(t.Context(), 60))(t)
			if !slices.Equal(a.Moves, cash.Moves) || len(a.Moves) != 1 {
				t.Errorf("moves %+v", a.Moves)
			}
			if a.Start != cash.Start.Amount || len(a.Days) != 61 || len(a.After) != 61 {
				t.Errorf("starts with %v, %d and %d days", a.Start, len(a.Days), len(a.After))
			}
			low := a.After[0]
			for i, after := range a.After {
				if a.Days[i] != cash.Days[i] || !after.Day.Equal(a.Days[i].Day) || after.Amount.Amount != a.Days[i].Amount.Amount-got.Price.Amount {
					t.Errorf("day %d: %v, %v", i, a.Days[i], after)
				}
				if after.Amount.Amount < low.Amount.Amount {
					low = after
				}
			}
			if a.Low != low {
				t.Errorf("lowest %v, not %v", a.Low, low)
			}
		})
	}
	_, api := usual(t)
	for _, try := range []PurchaseTry{{Price: ""}, {Price: "10", Month: day(6, 1)}} {
		if got := must(api.Purchase(t.Context(), try))(t); got.Ahead != nil {
			t.Errorf("%+v: %+v", try, got.Ahead)
		}
	}
}

func TestWhatWasKeptInAYear(t *testing.T) {
	for name, c := range map[string]struct {
		months  int
		in, out int64
		foreign bool
		loan    int64
		want    int64
	}{
		"a year":       {months: 12, in: 300000, out: 200000, want: 1200000},
		"eleven":       {months: 11, in: 300000, out: 200000},
		"nothing kept": {months: 12, in: 200000, out: 200000},
		"without rate": {months: 12, in: 300000, out: 200000, foreign: true},
		// That money is gone, though it is no spending. $3,600 are left, and $600 are less than a step.
		"after a loan":      {months: 12, in: 300000, out: 200000, loan: 70000, want: 300000},
		"almost all":        {months: 12, in: 300000, out: 200000, loan: 95000},
		"all to a loan":     {months: 12, in: 300000, out: 200000, loan: 100000},
		"more to the loans": {months: 12, in: 300000, out: 200000, loan: 120000},
	} {
		f, api := setup(t, pension(10000000), account("chk", domain.TypeChecking, usd(0)), account("gbp", domain.TypeChecking, money.New(9000, "GBP")), account("car", domain.TypeLoan, usd(-9000000)))
		for i := range c.months {
			first := time.Date(2026, time.February-time.Month(i), 1, 0, 0, 0, 0, time.UTC)
			kerneltest.Seed(t, f, kernel.Transactions, row("in-"+first.String(), first, c.in), row("out-"+first.String(), first, -c.out))
			if c.loan > 0 {
				from, to := row("from-"+first.String(), first, -c.loan), row("to-"+first.String(), first, c.loan)
				from.TransferAccountID, to.AccountID, to.TransferAccountID = "car", "car", from.AccountID
				kerneltest.Seed(t, f, kernel.Transactions, from, to)
			}
		}
		if c.foreign {
			abroad := row("abroad", day(2, 5), -100)
			abroad.AccountID, abroad.Amount = "gbp", money.New(-100, "GBP")
			kerneltest.Seed(t, f, kernel.Transactions, abroad)
		}
		got := must(api.Retirement(t.Context(), nil))(t).KeptYear
		if (got != nil) != (c.want > 0) || got != nil && *got != usd(c.want) {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// At 4% a year $100,000 and $10,000 are $114,000 after a year and $128,560 after two, while prices rise
// by 4.04%. In today's money that is $123,567.86.
func TestALowerReturn(t *testing.T) {
	_, api := setup(t, pension(10000000))
	try := Assumptions{Year: some(2028), Added: some(usd(1000000)), Spent: some(usd(1200000)), Return: some(700), Inflation: some(200)}
	got := must(api.Retirement(t.Context(), &try))(t)
	low := got.Lower
	if low == nil || low.Return != 400 || low.End != usd(12400000) || low.Years[2].Amount != low.End || low.LastsYears >= got.LastsYears || low.LastsYears == 0 || low.Years[0] != got.Years[0] {
		t.Fatalf("%+v of %d years", low, got.LastsYears)
	}
	// The same assumptions with 4% give the same answer, and nothing lower.
	try.Return = some(400)
	if same := must(api.Retirement(t.Context(), &try))(t); same.Lower != nil || same.End != low.End || same.LastsYears != low.LastsYears || len(same.Years) != len(low.Years) {
		t.Errorf("%+v", same)
	}
	try.Return, try.Year = some(700), nil
	if got = must(api.Retirement(t.Context(), &try))(t); got.Lower != nil {
		t.Errorf("without a year %+v", got.Lower)
	}
}
