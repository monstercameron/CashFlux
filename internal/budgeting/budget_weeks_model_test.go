// SPDX-License-Identifier: MIT

package budgeting

import (
	"maps"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
)

// weeksRow reads the numbers of one line from left to right.
type weeksRow struct {
	t      *testing.T
	line   int
	fields []string
}

func (r *weeksRow) number() int64 {
	r.t.Helper()
	if len(r.fields) == 0 {
		r.t.Fatalf("line %d is too short", r.line)
	}
	n, err := strconv.ParseInt(r.fields[0], 10, 64)
	if err != nil {
		r.t.Fatalf("line %d: %v", r.line, err)
	}
	r.fields = r.fields[1:]
	return n
}

// day is a day of the model, which counts from January 7, 2024.
func (r *weeksRow) day() time.Time {
	return time.Date(2024, time.January, 7+int(r.number()), 0, 0, 0, 0, time.UTC)
}

// grid is the first day of a week and a payday, which is -1 for none.
func (r *weeksRow) grid() Grid {
	out := Grid{WeekStart: time.Weekday(r.number())}
	if r.fields[0] == "-1" {
		r.number()
		return out
	}
	out.Payday = r.day()
	return out
}

func (r *weeksRow) added() map[string]int64 {
	out := map[string]int64{}
	for range r.number() {
		key := r.day().Format(time.DateOnly)
		out[key] = r.number()
	}
	return out
}

// Whatever weeks a budget counted by and however often they changed, its periods and what was added to them are what
// the proved model says: CashFlux.BudgetWeeks in formal/lean. There no day is in two periods or in none, no period
// that is over changes, and no added amount is lost.
func TestTheWeeksOfABudgetMatchTheProvedModel(t *testing.T) {
	rhythms := []domain.Period{domain.PeriodWeekly, domain.PeriodBiweekly, domain.PeriodSemimonthly, domain.PeriodMonthly, domain.PeriodQuarterly, domain.PeriodYearly}
	rows := leanvectors.Lines(t, "budget-weeks.tsv")
	for i, line := range rows {
		r := &weeksRow{t, i + 1, strings.Split(line, "\t")}
		before, since := rhythms[r.number()], rhythms[r.number()]
		budget := domain.Budget{ID: "b", Period: since, Limit: usd(300_00)}
		parted := ""
		if r.fields[0] == "-1" {
			r.number()
		} else {
			parted = r.day().Format(time.DateOnly)
		}
		first := r.day()
		begins := first.Format(time.DateOnly)
		budget.EffectiveFrom, budget.RolloverStart, budget.LimitHistory = first, first, map[string]int64{begins: 300_00}
		if parted != "" {
			budget.PeriodHistory = map[string]domain.Period{begins: before, parted: since}
		}
		says, household := r.number() == 1, r.grid()
		if says {
			budget.GridHistory = map[string]Grid{begins: household}
		}
		if r.fields[0] == "-1" {
			r.number()
		} else if day, was := r.day().Format(time.DateOnly), r.grid(); says {
			budget.GridHistory = map[string]Grid{begins: was, day: household}
		}
		budget.PeriodBoosts = r.added()
		for range r.number() {
			day, next := r.day(), r.grid()
			var err error
			if budget, err = ChangeGrid(budget, household, next, day); err != nil {
				t.Fatalf("line %d: %v", i+1, err)
			}
			household = next
		}
		for range r.number() {
			day, start, end := r.day(), r.day(), r.day()
			if from, until := RangeOn(budget, day, household.WeekStart, household.Payday); !from.Equal(start) || !until.Equal(end) {
				t.Errorf("line %d: %s is in the %d days from %s, want the %d from %s", i+1, day.Format(time.DateOnly),
					dateutil.DaysBetween(from, until), from.Format(time.DateOnly), dateutil.DaysBetween(start, end), start.Format(time.DateOnly))
			}
		}
		if want := r.added(); !maps.Equal(budget.PeriodBoosts, want) {
			t.Errorf("line %d: added %v, want %v", i+1, budget.PeriodBoosts, want)
		}
		if len(r.fields) > 0 {
			t.Fatalf("line %d has %d numbers that nobody read", i+1, len(r.fields))
		}
	}
	if len(rows) < 400 {
		t.Errorf("only %d lines", len(rows))
	}
}
