// SPDX-License-Identifier: MIT

package budgeting

import (
	"math"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func onDay(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}

func monthly(limit int64) domain.Budget {
	return StartBudget(domain.Budget{ID: "food", Period: domain.PeriodMonthly, Limit: money.New(limit, "USD")}, onDay("2026-01-15"), time.Sunday, time.Time{})
}

func baseOn(t *testing.T, b domain.Budget, day string) int64 {
	t.Helper()
	start, _ := PeriodRangeAnchored(b.Period, onDay(day), time.Sunday, time.Time{})
	base, err := BudgetBaseAt(b, start)
	if err != nil {
		t.Fatal(err)
	}
	return base.Amount
}

func TestLimitFromKeepsEarlierPeriods(t *testing.T) {
	b, err := LimitFrom(monthly(40000), 50000, onDay("2026-04-20"), time.Sunday, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	for day, want := range map[string]int64{"2026-01-31": 40000, "2026-03-31": 40000, "2026-04-01": 50000, "2026-12-01": 50000} {
		if got := baseOn(t, b, day); got != want {
			t.Errorf("%s: got %d, want %d", day, got, want)
		}
	}
	// Setting March to April's amount is a change for March, although the standing amount is equal.
	b, err = LimitFrom(b, 50000, onDay("2026-03-02"), time.Sunday, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if got := baseOn(t, b, "2026-03-15"); got != 50000 {
		t.Errorf("March: got %d, want 50000", got)
	}
	if got := baseOn(t, b, "2026-02-15"); got != 40000 {
		t.Errorf("February: got %d, want 40000", got)
	}
}

func TestLimitFromZeroAndErrors(t *testing.T) {
	original := monthly(40000)
	b, err := LimitFrom(original, 0, onDay("2026-05-01"), time.Sunday, time.Time{})
	if err != nil || baseOn(t, b, "2026-05-10") != 0 || b.Limit.Amount != 40000 {
		t.Errorf("got %+v, %v", b, err)
	}
	if len(original.LimitHistory) != 1 {
		t.Error("the original budget's history was changed in place")
	}
	if _, err := LimitFrom(original, -1, onDay("2026-05-01"), time.Sunday, time.Time{}); err == nil {
		t.Error("a negative limit was accepted")
	}
	if _, err := LimitFrom(original, 1, time.Time{}, time.Sunday, time.Time{}); err == nil {
		t.Error("a missing date was accepted")
	}
}

func TestStartCarryUsesTheAmountOfItsPeriod(t *testing.T) {
	planned, err := LimitFrom(monthly(40000), 70000, onDay("2026-06-01"), time.Sunday, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := StartCarry(planned, onDay("2026-04-10"), time.Sunday, time.Time{})
	if err != nil || !b.RolloverStart.Equal(onDay("2026-04-01")) {
		t.Fatalf("starts %v, %v", b.RolloverStart, err)
	}
	if got := baseOn(t, b, "2026-04-10"); got != 40000 {
		t.Errorf("April took the amount planned for June: %d", got)
	}
}

func TestReachesIsExact(t *testing.T) {
	for _, test := range []struct {
		part, whole int64
		want        bool
	}{{80, 100, true}, {79, 100, false}, {7, 9, false}, {8, 9, true}, {math.MaxInt64, math.MaxInt64, true},
		{7378697629483820646, math.MaxInt64, true}, {7378697629483820645, math.MaxInt64, false}} {
		if got := reaches(test.part, test.whole, 0.8); got != test.want {
			t.Errorf("reaches(%d, %d) = %v", test.part, test.whole, got)
		}
	}
	if got := percent(money.New(math.MaxInt64/2, "USD"), money.New(math.MaxInt64, "USD")); got != 49 {
		t.Errorf("a large percentage overflowed: %d", got)
	}
}

func TestReduceToFitNeverLeavesThePlanAboveTheMoney(t *testing.T) {
	for assigned := int64(100); assigned < 5000; assigned += 37 {
		for received := assigned / 5; received < assigned; received += 41 {
			f := FundingRead{Expected: assigned, Assigned: assigned, Received: received}
			pct := f.ReduceToFitPct()
			if pct == 0 {
				t.Fatalf("no reduction from %d to %d", assigned, received)
			}
			if after := AdjustedLimit(assigned, pct); after > received {
				t.Fatalf("%v%% of %d leaves %d, more than the %d received", pct, assigned, after, received)
			}
		}
	}
}
