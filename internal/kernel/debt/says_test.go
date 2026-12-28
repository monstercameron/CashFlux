// SPDX-License-Identifier: MIT

package debt

import (
	"testing"
	"time"
)

func TestWhichDebtsAreGoneFirst(t *testing.T) {
	on := func(month time.Month, day int) time.Time { return time.Date(2027, month, day, 0, 0, 0, 0, time.UTC) }
	for name, c := range map[string]struct {
		effect Effect
		done   []time.Time
		want   int
	}{
		"no debts":            {Sooner, nil, 0},
		"it never ends":       {Still, []time.Time{on(3, 5)}, 0},
		"one":                 {Sooner, []time.Time{on(3, 5)}, 1},
		"two in a month":      {Sooner, []time.Time{on(3, 5), on(3, 20), on(4, 5)}, 2},
		"the same day later":  {Sooner, []time.Time{on(3, 5), on(4, 5)}, 1},
		"a year later":        {Sooner, []time.Time{on(3, 5), on(3, 5).AddDate(1, 0, 0)}, 1},
		"all of them":         {Same, []time.Time{on(3, 5), on(3, 6), on(3, 7)}, 3},
		"one is not gone yet": {Sooner, []time.Time{on(3, 5), {}}, 1},
	} {
		stop := Stop{Effect: c.effect}
		for _, day := range c.done {
			stop.Road.Debts = append(stop.Road.Debts, RoadDebt{Done: day})
		}
		if got := stop.GoneFirst(); len(got) != c.want {
			t.Errorf("%s: %d, want %d", name, len(got), c.want)
		}
	}
}

func TestAPaymentDayThatHasPassed(t *testing.T) {
	today := time.Date(2027, time.March, 5, 0, 0, 0, 0, time.UTC)
	for day, want := range map[time.Time]bool{{}: false, today: false, today.AddDate(0, 0, 1): false, today.AddDate(0, 0, -1): true} {
		if got := (Next{Day: day}).Passed(today); got != want {
			t.Errorf("%v: %v", day, got)
		}
	}
}
