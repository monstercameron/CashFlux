// SPDX-License-Identifier: MIT

package budgetview

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/money"
)

func flexMeterView(spent, target int64) budgeting.FlexView {
	return budgeting.FlexView{Spent: money.New(spent, "USD"), Target: money.New(target, "USD"), Remaining: money.New(target-spent, "USD"), Over: spent > target}
}

func TestFlexDaysLeftPreservesElapsedHourCeiling(t *testing.T) {
	start := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		remaining time.Duration
		want      int
	}{{-time.Nanosecond, 0}, {0, 0}, {time.Nanosecond, 1}, {24 * time.Hour, 1}, {24*time.Hour + time.Nanosecond, 2}, {48 * time.Hour, 2}} {
		if got := FlexDaysLeft(start, start.Add(tc.remaining)); got != tc.want {
			t.Fatalf("remaining%s days%d want%d", tc.remaining, got, tc.want)
		}
	}
	// A wall-calendar two-day span crossing the spring change is 47 elapsed
	// hours, so it still reads two days rather than using a new calendar policy.
	from := time.Date(2026, 3, 7, 12, 0, 0, 0, time.FixedZone("before", -5*3600))
	to := time.Date(2026, 3, 9, 12, 0, 0, 0, time.FixedZone("after", -4*3600))
	if got := FlexDaysLeft(from, to); got != 2 {
		t.Fatal(got)
	}
}
