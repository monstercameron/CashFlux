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

func TestWindowPlanIgnoresClockChanges(t *testing.T) {
	start := time.Date(2026, time.March, 8, 0, 0, 0, 0, time.FixedZone("EST", -5*60*60))
	end := time.Date(2026, time.March, 15, 0, 0, 0, 0, time.FixedZone("EDT", -4*60*60))
	monthly := []budgeting.Status{{Budget: domain.Budget{ID: "m", Period: domain.PeriodMonthly, Limit: money.New(31000, "USD")}}}
	if got, _, issues := WindowPlan(monthly, start, end, currency.Rates{Base: "USD"}); got != 7000 || len(issues) != 0 {
		t.Fatalf("got %d, %v for a week across the spring clock change, want 7000", got, issues)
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
	// A week with a new limit counts that one, and the week before it the old one. A new limit of a
	// monthly budget starts with the next month.
	weekly := []budgeting.Status{{Budget: domain.Budget{ID: "w", Period: domain.PeriodWeekly, Limit: money.New(60000, "USD"), LimitHistory: map[string]int64{"2026-01-01": 50000, "2026-10-19": 60000}}}}
	changed := []budgeting.Status{{Budget: domain.Budget{ID: "m", Period: domain.PeriodMonthly, Limit: money.New(31000, "USD"), LimitHistory: map[string]int64{"2026-01-01": 62000, "2026-10-19": 31000}}}}
	for _, tt := range []struct {
		statuses []budgeting.Status
		from     int
		want     int64
	}{{weekly, 19, 58710}, {weekly, 12, 48925}, {changed, 19, 14000}} {
		if got, _, issues := WindowPlan(tt.statuses, day(time.October, tt.from), day(time.October, tt.from+7), rates); got != tt.want || len(issues) != 0 {
			t.Errorf("%s from October %d: got %d, %v; want %d", tt.statuses[0].Budget.ID, tt.from, got, issues, tt.want)
		}
	}
	// A full month plan weights each part of the month by the weekly limit in force during it:
	// Oct 1..18 (18 days) at $500/wk ($2,166.67/mo) = $1,258.07; Oct 19..31 (13 days) at $600/wk ($2,600/mo) = $1,090.32.
	if got, _, issues := WindowPlan(weekly, day(time.October, 1), day(time.November, 1), rates); got != 234839 || len(issues) != 0 {
		t.Errorf("full October weekly plan with mid-month change: got %d, %v; want 234839", got, issues)
	}
	if got := WindowMonthlyPlanByBudget(weekly, day(time.October, 1), day(time.November, 1), rates)["w"]; got != 234839 {
		t.Errorf("WindowMonthlyPlanByBudget full October weekly plan: got %d; want 234839", got)
	}
	// A budget that began within the month counts with its prorated part from EffectiveFrom through month end
	// (Oct 19..31 = 13 of 31 days of $310/mo = $130.00). One that begins later counts nothing.
	for begins, want := range map[time.Time]int64{day(time.October, 19): 13000, day(time.November, 1): 0} {
		begun := domain.Budget{ID: "b", Period: domain.PeriodSemimonthly, Limit: money.New(15500, "USD"), EffectiveFrom: begins, LimitHistory: map[string]int64{begins.Format(time.DateOnly): 15500}}
		if got, _, issues := WindowPlan([]budgeting.Status{{Budget: begun}}, day(time.October, 1), day(time.November, 1), rates); got != want || len(issues) != 0 {
			t.Errorf("a budget from %s: got %d, %v; want %d", begins.Format(time.DateOnly), got, issues, want)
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
