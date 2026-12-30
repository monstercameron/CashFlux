// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A week and two weeks that began in the month before keep their amount, every other period changes with the day.
func TestAmountStart(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	for _, tt := range []struct {
		period    domain.Period
		day, want time.Time
		payday    time.Time
	}{
		{period: domain.PeriodWeekly, day: day(4, 1), want: day(4, 5)},
		{period: domain.PeriodWeekly, day: day(4, 4), want: day(4, 5)},
		{period: domain.PeriodWeekly, day: day(4, 7), want: day(4, 5)},
		{period: domain.PeriodWeekly, day: day(3, 31), want: day(3, 29)},
		{period: domain.PeriodWeekly, day: day(3, 1), want: day(3, 1)},
		{period: domain.PeriodWeekly, day: day(1, 1), want: day(1, 4)},
		{period: domain.PeriodBiweekly, day: day(4, 1), want: day(4, 3), payday: day(3, 20)},
		{period: domain.PeriodBiweekly, day: day(4, 20), want: day(4, 17), payday: day(3, 20)},
		{period: domain.PeriodSemimonthly, day: day(4, 20), want: day(4, 16)},
		{period: domain.PeriodMonthly, day: day(4, 20), want: day(4, 1)},
		{period: domain.PeriodQuarterly, day: day(5, 20), want: day(4, 1)},
		{period: domain.PeriodYearly, day: day(5, 20), want: day(1, 1)},
	} {
		if got := AmountStart(domain.Budget{Period: tt.period}, tt.day, time.Sunday, tt.payday); !got.Equal(tt.want) {
			t.Errorf("%s on %s: %s, want %s", tt.period, tt.day.Format(time.DateOnly), got.Format(time.DateOnly), tt.want.Format(time.DateOnly))
		}
	}
}

// Whatever the week, the payday and the day: the days of earlier months keep their amount, the first whole
// period has the new one, and a change for today holds today.
func TestNewAmountKeepsEarlierMonths(t *testing.T) {
	for i := range 2000 {
		period := []domain.Period{domain.PeriodWeekly, domain.PeriodBiweekly}[i%2]
		weekStart, payday := time.Weekday(i%7), time.Time{}
		if i%3 == 0 {
			payday = time.Date(2026, 1, 1+i%14, 0, 0, 0, 0, time.UTC)
		}
		day := time.Date(2026, 1, 1+(i*37)%400, 0, 0, 0, 0, time.UTC)
		now := day.AddDate(0, 0, []int{0, 0, -20, 3}[i%4]).Add(15 * time.Hour)
		b := domain.Budget{ID: "b", Period: period, Limit: money.New(10000, "USD"), LimitHistory: map[string]int64{"2025-12-01": 7000, "2026-02-20": 10000}}
		amount := int64((i * 791) % 30000)
		got, err := NewAmount(b, amount, day, now, weekStart, payday)
		if err != nil {
			t.Fatal(err)
		}
		name := fmt.Sprintf("%d: %s on %s, today %s", i, period, day.Format(time.DateOnly), now.Format(time.DateOnly))
		for d := dateutil.AddMonths(dateutil.MonthStart(day), -2); d.Before(dateutil.MonthStart(day)); d = d.AddDate(0, 0, 1) {
			was, _ := BudgetBaseAt(b, d)
			if has, err := BudgetBaseAt(got, d); err != nil || has != was {
				t.Fatalf("%s: %s has %v, had %v (%v)", name, d.Format(time.DateOnly), has, was, err)
			}
		}
		from := AmountStart(domain.Budget{Period: period}, day, weekStart, payday)
		if has, err := BudgetBaseAt(got, from); err != nil || has.Amount != amount {
			t.Fatalf("%s: from %s it has %v (%v), want %d", name, from.Format(time.DateOnly), has, err, amount)
		}
		if standing, err := StandingAmount(got, day, weekStart, payday); err != nil || standing.Amount != amount {
			t.Fatalf("%s: it stands at %v (%v), want %d", name, standing, err, amount)
		}
		if !AmountCounts(b, day, now, weekStart, payday).Equal(day) {
			if len(got.PeriodBoosts) != 0 {
				t.Fatalf("%s: a one-time change for a period that does not run: %v", name, got.PeriodBoosts)
			}
			continue
		}
		start, end := PeriodRangeAnchored(period, day, weekStart, payday)
		had, _ := BaseInPeriod(b, start, end)
		was, _ := StandingAmount(b, day, weekStart, payday)
		has, err := BaseInPeriod(got, start, end)
		if total := has.Amount + got.PeriodBoost(start); err != nil || total != max(had.Amount+amount-was.Amount, 0) {
			t.Fatalf("%s: the period of the day has %d (%v), want %d", name, total, err, max(had.Amount+amount-was.Amount, 0))
		}
	}
}

// A month that has not begun is looked at in the first whole week, one that runs or is over is not.
func TestViewPeriodAhead(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	for _, tt := range []struct{ anchor, now, want time.Time }{
		{day(4, 1), day(3, 25), day(4, 5)},
		{day(4, 1), day(4, 1), day(4, 1)},
		{day(4, 1), day(5, 9), day(4, 1)},
		{day(4, 2), day(3, 25), day(4, 2)},
	} {
		in := ViewPeriod{Anchor: tt.anchor, Now: tt.now}
		if got := in.Own(domain.Budget{Period: domain.PeriodWeekly}); !got.Anchor.Equal(tt.want) {
			t.Errorf("%s seen on %s: %s, want %s", tt.anchor.Format(time.DateOnly), tt.now.Format(time.DateOnly), got.Anchor.Format(time.DateOnly), tt.want.Format(time.DateOnly))
		}
	}
}
