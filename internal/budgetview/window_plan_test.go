// SPDX-License-Identifier: MIT

package budgetview

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestDaysBetweenIgnoresClockChanges(t *testing.T) {
	start := time.Date(2026, time.March, 8, 0, 0, 0, 0, time.FixedZone("EST", -5*60*60))
	end := time.Date(2026, time.March, 15, 0, 0, 0, 0, time.FixedZone("EDT", -4*60*60))
	if got := daysBetween(start, end); got != 7 {
		t.Fatalf("got %d days across the spring clock change, want 7", got)
	}
}

func TestWindowPlan(t *testing.T) {
	day := func(month time.Month, day int) time.Time { return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC) }
	monthly := domain.Budget{ID: "m", Period: domain.PeriodMonthly, Limit: money.New(31000, "USD"), LimitHistory: map[string]int64{"2026-01-01": 28000, "2026-03-01": 31000}}
	yearly := domain.Budget{ID: "y", Period: domain.PeriodYearly, Limit: money.New(12000, "USD")}
	saving := domain.Budget{ID: "s", Period: domain.PeriodMonthly, Limit: money.New(99900, "USD"), Direction: domain.DirectionSave}
	unrated := domain.Budget{ID: "u", Period: domain.PeriodMonthly, Limit: money.New(5000, "XXX")}
	statuses := []budgeting.Status{{Budget: monthly}, {Budget: yearly}, {Budget: saving}}
	rates := currency.Rates{Base: "USD"}
	for _, tt := range []struct {
		start, end time.Time
		want       int64
	}{
		{day(time.March, 1), day(time.April, 1), 32000},
		{day(time.February, 1), day(time.April, 1), 29000 + 32000},
		{day(time.February, 1), day(time.February, 8), 7250},
		{day(time.February, 22), day(time.March, 2), 7250 + 1032},
	} {
		if got, excluded, issues := WindowPlan(statuses, tt.start, tt.end, rates); got != tt.want || excluded != 0 || len(issues) != 0 {
			t.Errorf("%s to %s: got %d, %d, %v; want %d", tt.start, tt.end, got, excluded, issues, tt.want)
		}
	}
	got, excluded, issues := WindowPlan(append(statuses, budgeting.Status{Budget: unrated}), day(time.March, 1), day(time.April, 1), rates)
	if got != 32000 || excluded != 1 || len(issues) != 1 {
		t.Errorf("without a rate: got %d, %d, %v", got, excluded, issues)
	}
	if _, _, issues := WindowPlan(statuses, day(time.March, 1), day(time.March, 1), rates); len(issues) != 1 {
		t.Error("an empty window was accepted")
	}
}
