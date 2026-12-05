// SPDX-License-Identifier: MIT

package coverplan

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestNextPeriodOptionAndImpactAcrossCadences(t *testing.T) {
	tr := func(key string, args ...any) string {
		switch key {
		case "coverAll.sourceNextWeekWindow":
			return fmt.Sprintf("Next week's budget (%s)", args...)
		case "coverAll.sourceNextMonthWindow":
			return fmt.Sprintf("Next month's budget (%s)", args...)
		case "coverAll.sourceNextQuarterWindow":
			return fmt.Sprintf("Next quarter's budget (%s)", args...)
		case "coverAll.sourceNextYearWindow":
			return fmt.Sprintf("Next year's budget (%s)", args...)
		case "coverAll.nextPeriodImpact":
			return fmt.Sprintf("%s: %s -> %s; %s: %s -> %s", args...)
		default:
			return key
		}
	}
	fmtM := func(m money.Money) string { return fmt.Sprintf("$%.2f", float64(m.Amount)/100) }

	cases := []struct {
		name       string
		period     domain.Period
		anchor     time.Time
		limit      int64
		shortfall  int64
		wantOption string
		wantImpact string
	}{
		{
			name:       "quarterly Q4 crossing into new year Q1",
			period:     domain.PeriodQuarterly,
			anchor:     time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC),
			limit:      60000,
			shortfall:  3000,
			wantOption: "Next quarter's budget (Q1 2027 (Jan–Mar 2027))",
			wantImpact: "Q4 2026 (Oct–Dec 2026): $600.00 -> $630.00; Q1 2027 (Jan–Mar 2027): $600.00 -> $570.00",
		},
		{
			name:       "monthly December into January",
			period:     domain.PeriodMonthly,
			anchor:     time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC),
			limit:      20000,
			shortfall:  3730,
			wantOption: "Next month's budget (Jan 2027)",
			wantImpact: "Dec 2026: $200.00 -> $237.30; Jan 2027: $200.00 -> $162.70",
		},
		{
			name:       "weekly crossing into next week",
			period:     domain.PeriodWeekly,
			anchor:     time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC),
			limit:      10000,
			shortfall:  1500,
			wantOption: "Next week's budget (Dec 6–Dec 12, 2026)",
			wantImpact: "Nov 29–Dec 5, 2026: $100.00 -> $115.00; Dec 6–Dec 12, 2026: $100.00 -> $85.00",
		},
		{
			name:       "yearly 2026 into 2027",
			period:     domain.PeriodYearly,
			anchor:     time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC),
			limit:      120000,
			shortfall:  10000,
			wantOption: "Next year's budget (2027)",
			wantImpact: "2026: $1200.00 -> $1300.00; 2027: $1200.00 -> $1100.00",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			start, end := budgeting.PeriodRangeAnchored(tc.period, tc.anchor, time.Sunday, time.Time{})
			_, nextEnd := budgeting.PeriodRangeAnchored(tc.period, end, time.Sunday, time.Time{})
			over := Over{
				ID:        "b1",
				Name:      "Travel",
				Currency:  "USD",
				Period:    tc.period,
				Limit:     money.New(tc.limit, "USD"),
				Shortfall: money.New(tc.shortfall, "USD"),
				ThisStart: start,
				ThisEnd:   end,
				NextStart: end,
				NextEnd:   nextEnd,
			}
			gotOpt := NextPeriodOptionText(over, tr)
			if gotOpt != tc.wantOption {
				t.Fatalf("NextPeriodOptionText() = %q, want %q", gotOpt, tc.wantOption)
			}
			if tc.period == domain.PeriodQuarterly && strings.Contains(strings.ToLower(gotOpt), "month") {
				t.Fatalf("quarterly option mentioned month: %q", gotOpt)
			}
			gotImpact := NextPeriodImpactText(over, tr, fmtM)
			if gotImpact != tc.wantImpact {
				t.Fatalf("NextPeriodImpactText() = %q, want %q", gotImpact, tc.wantImpact)
			}
		})
	}
}
