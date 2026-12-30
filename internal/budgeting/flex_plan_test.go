// SPDX-License-Identifier: MIT

package budgeting

import (
	"errors"
	"maps"
	"math"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// overMonths is what a view allows when every month has the same amount.
func overMonths(monthly int64, start, end time.Time, base string) (money.Money, error) {
	plan := FlexPlan{Usual: money.New(monthly, base)}
	return plan.Over(start, end, plan.In, currency.Rates{Base: base})
}

func TestFlexWindowTargetPreservesCalendarProrationAndSegmentRounding(t *testing.T) {
	for _, tc := range []struct {
		name       string
		monthly    int64
		start, end time.Time
		want       int64
	}{
		{"week", 30000, flexDate(2026, 4, 6), flexDate(2026, 4, 13), 7000},
		{"quarter", 30000, flexDate(2026, 4, 1), flexDate(2026, 7, 1), 90000},
		{"partial months", 30000, flexDate(2026, 4, 29), flexDate(2026, 5, 4), 4903},
		{"leap month", 29000, flexDate(2024, 2, 1), flexDate(2024, 3, 1), 29000},
		{"per-segment rounding stays independent", 1, flexDate(2026, 5, 31), flexDate(2026, 6, 2), 0},
		{"half away positive", 15, flexDate(2026, 4, 1), flexDate(2026, 4, 2), 1},
		{"half away negative", -15, flexDate(2026, 4, 1), flexDate(2026, 4, 2), -1},
		{"empty", 30000, flexDate(2026, 4, 1), flexDate(2026, 4, 1), 0},
		{"reversed", 30000, flexDate(2026, 4, 2), flexDate(2026, 4, 1), 0},
		{"full extreme monthly amount", math.MaxInt64, flexDate(2026, 4, 1), flexDate(2026, 5, 1), math.MaxInt64},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := overMonths(tc.monthly, tc.start, tc.end, "USD")
			if err != nil || got != money.New(tc.want, "USD") {
				t.Fatalf("got %v %v; want%d USD", got, err, tc.want)
			}
		})
	}
}

func TestFlexWindowTargetUsesWallDatesAcrossTimezonesAndRejectsAggregateOverflow(t *testing.T) {
	start := time.Date(2026, 3, 8, 23, 30, 0, 0, time.FixedZone("west", -5*3600))
	end := time.Date(2026, 3, 15, 1, 30, 0, 0, time.FixedZone("east", -4*3600))
	got, err := overMonths(31000, start, end, "EUR")
	if err != nil || got != money.New(7000, "EUR") {
		t.Fatalf("elapsed hours changed calendar target: %v %v", got, err)
	}
	got, err = overMonths(math.MaxInt64, flexDate(2026, 4, 1), flexDate(2026, 7, 1), "USD")
	if !errors.Is(err, money.ErrOverflow) || got.Amount != 0 {
		t.Fatalf("aggregate overflow became a valid target: %v %v", got, err)
	}
}

// Whatever is changed in whatever order, no other month than those meant gets another amount.
func TestFlexPlanKeepsOtherMonths(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	first := flexDate(2025, 1, 1)
	month := func(i int) time.Time { return first.AddDate(0, i, 14) }
	const months = 30
	for range 400 {
		plan := FlexPlan{Usual: usd(random.Int64N(4) * 100)}
		only := map[int]money.Money{}
		var usual [months]money.Money
		for i := range usual {
			usual[i] = plan.Usual
		}
		for range 12 {
			at, amount, forGood := random.IntN(months), usd(random.Int64N(4)*100), random.IntN(2) == 0
			before := FlexPlan{Usual: plan.Usual, Before: append([]FlexBefore(nil), plan.Before...), Only: maps.Clone(plan.Only)}
			next := plan.With(month(at), amount, forGood)
			if !reflect.DeepEqual(before.Before, append([]FlexBefore(nil), plan.Before...)) || !maps.Equal(before.Only, plan.Only) {
				t.Fatal("With changed the plan it was asked of")
			}
			delete(only, at)
			if forGood {
				for i := at; i < months; i++ {
					usual[i] = amount
				}
			} else if amount != usual[at] { // the usual amount is no exception
				only[at] = amount
			}
			raw, err := next.Stored()
			if err != nil {
				t.Fatal(err)
			}
			if plan, err = ReadFlexPlan(raw, next.Usual); err != nil {
				t.Fatal(err)
			}
			for i := range months {
				want, ok := only[i]
				if !ok {
					want = usual[i]
				}
				if plan.In(month(i)) != want || plan.UsualIn(month(i)) != usual[i] {
					t.Fatalf("month %d has %v, usually %v, want %v and %v: %+v", i, plan.In(month(i)), plan.UsualIn(month(i)), want, usual[i], plan)
				}
			}
		}
	}
}

func TestFlexPlanOverMonthsOfItsOwn(t *testing.T) {
	plan := FlexPlan{Usual: usd(30000)}.With(flexDate(2026, 5, 20), usd(62000), false).With(flexDate(2026, 6, 1), usd(60000), true)
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2})}
	for _, tt := range []struct {
		start, end time.Time
		want       int64
	}{
		{flexDate(2026, 4, 1), flexDate(2026, 7, 1), 30000 + 62000 + 60000},
		{flexDate(2026, 4, 30), flexDate(2026, 5, 2), 1000 + 2000},
	} {
		if got, err := plan.Over(tt.start, tt.end, plan.In, rates); err != nil || got != usd(tt.want) {
			t.Errorf("%s: got %v, %v, want %d", tt.start, got, err, tt.want)
		}
	}
	if got, err := plan.Over(flexDate(2026, 5, 1), flexDate(2026, 6, 1), plan.UsualIn, rates); err != nil || got != usd(30000) {
		t.Errorf("usually: %v, %v", got, err)
	}
	// The household counted in euros until May.
	old := FlexPlan{Usual: usd(100), Before: []FlexBefore{{Month: "2026-05", Amount: money.New(10000, "EUR")}}}
	if got, err := old.Over(flexDate(2026, 4, 1), flexDate(2026, 5, 1), old.In, rates); err != nil || got != usd(20000) {
		t.Errorf("an earlier currency: %v, %v", got, err)
	}
	if _, err := old.Over(flexDate(2026, 4, 1), flexDate(2026, 5, 1), old.In, currency.Rates{Base: "USD"}); !errors.Is(err, currency.ErrUnknownRate) {
		t.Errorf("without a rate: %v", err)
	}
	if _, err := ReadFlexPlan("{", usd(1)); err == nil {
		t.Error("a damaged plan was read")
	}
}

// TestFlexPlanRoundsAnEarlierCurrencyOnce: half of April at 1.5 dollars for a euro is 2.25 of the 3 cents. Converted and rounded
// first, it would be half of 5 cents, and 3.
func TestFlexPlanRoundsAnEarlierCurrencyOnce(t *testing.T) {
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.5})}
	plan := FlexPlan{Usual: usd(100), Before: []FlexBefore{{Month: "2026-05", Amount: money.New(3, "EUR")}}}
	if got, err := plan.Over(flexDate(2026, 4, 1), flexDate(2026, 4, 16), plan.In, rates); err != nil || got != usd(2) {
		t.Errorf("half of April: %v, %v, want 2 cents", got, err)
	}
}
