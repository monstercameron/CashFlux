// SPDX-License-Identifier: MIT

package budgeting

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestMendFirstDay(t *testing.T) {
	day := func(month time.Month, day int) time.Time { return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC) }
	sunday, monday := Grid{WeekStart: time.Sunday}, Grid{WeekStart: time.Monday}
	for name, c := range map[string]struct {
		period      domain.Period
		grid        Grid
		began       time.Time
		carry       time.Time
		history     map[string]int64
		wants       time.Time
		first, then int64 // the limits of the period that begins on wants and of the one before it
	}{
		"weekly to monthly":                {domain.PeriodMonthly, sunday, day(3, 15), day(3, 1), map[string]int64{"2026-03-01": 400}, day(3, 1), 400, 0},
		"and changed again a month later":  {domain.PeriodMonthly, sunday, day(3, 15), day(3, 1), map[string]int64{"2026-03-01": 400, "2026-04-01": 500}, day(3, 1), 400, 0},
		"and changed again in March":       {domain.PeriodMonthly, sunday, day(3, 15), day(3, 1), map[string]int64{"2026-02-01": 0, "2026-03-01": 500}, day(3, 1), 500, 0},
		"weekly to monthly in April":       {domain.PeriodMonthly, sunday, day(3, 29), day(4, 1), map[string]int64{"2026-04-01": 400}, day(4, 1), 400, 0},
		"monthly from January, now weekly": {domain.PeriodWeekly, sunday, day(1, 1), day(3, 15), map[string]int64{"2026-03-15": 400}, day(1, 4), 400, 0},
		"monday to sunday":                 {domain.PeriodWeekly, sunday, day(3, 16), day(3, 15), map[string]int64{"2026-03-15": 100}, day(3, 15), 100, 0},
		"sunday to monday":                 {domain.PeriodWeekly, monday, day(3, 15), day(3, 16), map[string]int64{"2026-03-16": 100}, day(3, 16), 100, 0},
		"planned for April, now weekly":    {domain.PeriodWeekly, sunday, day(4, 1), day(3, 15), map[string]int64{"2026-03-15": 100}, day(3, 29), 100, 0},
		"in order":                         {domain.PeriodMonthly, sunday, day(3, 1), day(3, 1), map[string]int64{"2026-03-01": 100}, day(3, 1), 100, 0},
		"raised for the days before":       {domain.PeriodSemimonthly, sunday, day(3, 16), day(3, 16), map[string]int64{"2026-02-16": 0, "2026-03-01": 130}, day(3, 16), 130, 0},
		"no first day":                     {domain.PeriodMonthly, sunday, time.Time{}, day(3, 1), map[string]int64{"2026-03-01": 100}, time.Time{}, 100, 100},
		"nothing recorded":                 {domain.PeriodMonthly, sunday, day(3, 15), day(3, 1), nil, day(3, 1), 100, 0},
		"no carry-over":                    {domain.PeriodMonthly, sunday, day(3, 15), time.Time{}, map[string]int64{"2026-03-01": 100}, day(3, 1), 100, 0},
		"begun within a month":             {domain.PeriodMonthly, sunday, day(3, 15), day(3, 15), map[string]int64{"2026-03-15": 100}, day(3, 1), 100, 0},
		"begun within a changed month":     {domain.PeriodMonthly, sunday, day(3, 15), day(3, 1), map[string]int64{"2026-02-01": 0, "2026-03-15": 100, "2026-04-01": 300}, day(3, 1), 100, 0},
		"begun within a quarter":           {domain.PeriodQuarterly, sunday, day(3, 15), day(3, 15), map[string]int64{"2026-03-15": 900}, day(1, 1), 900, 0},
		"begun within a year":              {domain.PeriodYearly, sunday, day(3, 15), time.Time{}, map[string]int64{"2026-03-15": 900, "2027-01-01": 500}, day(1, 1), 900, 0},
		"begun within half a month":        {domain.PeriodSemimonthly, sunday, day(3, 20), day(3, 20), map[string]int64{"2026-03-20": 60}, day(3, 16), 60, 0},
		"amounts of other weeks":           {domain.PeriodWeekly, sunday, day(3, 16), day(3, 15), map[string]int64{"2026-03-16": 100}, day(3, 15), 100, 0},
		"a carry-over of other weeks":      {domain.PeriodWeekly, sunday, day(3, 16), day(3, 16), map[string]int64{"2026-03-15": 100}, day(3, 15), 100, 0},
		"a date that is none":              {domain.PeriodMonthly, sunday, day(3, 15), day(3, 1), map[string]int64{"soon": 100}, day(3, 15), -1, -1},
		"a period this app does not know":  {"daily", sunday, day(3, 15), day(3, 1), map[string]int64{"2026-03-01": 100}, day(3, 15), 100, 0},
	} {
		b := domain.Budget{ID: "b", Period: c.period, Limit: usd(100), EffectiveFrom: c.began, RolloverStart: c.carry, LimitHistory: c.history}
		got := MendFirstDay(b, c.grid)
		if !got.EffectiveFrom.Equal(c.wants) {
			t.Errorf("%s: begins on %s, want %s", name, got.EffectiveFrom.Format(time.DateOnly), c.wants.Format(time.DateOnly))
		}
		if again := MendFirstDay(got, c.grid); !reflect.DeepEqual(again, got) {
			t.Errorf("%s: a second time it changed %+v to %+v", name, got, again)
		}
		for at := c.began; !at.IsZero() && at.Before(day(12, 32)); at = at.AddDate(0, 0, 1) {
			was, _ := BudgetBaseAt(b, at)
			if now, _ := BudgetBaseAt(got, at); now != was && !at.Before(c.wants) {
				t.Errorf("%s: %s had %v and now has %v", name, at.Format(time.DateOnly), was, now)
			}
		}
		if c.first < 0 {
			continue
		}
		got.EffectiveFrom = c.wants
		first, err := BudgetBaseAt(got, c.wants)
		before, err2 := BudgetBaseAt(got, c.wants.AddDate(0, 0, -1))
		if err != nil || err2 != nil || first.Amount != c.first || !c.wants.IsZero() && before.Amount != c.then {
			t.Errorf("%s: the first period has %v and the day before %v, %v, %v", name, first, before, err, err2)
		}
	}
}
