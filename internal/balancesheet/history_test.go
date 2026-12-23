// SPDX-License-Identifier: MIT

package balancesheet

import (
	"slices"
	"testing"
	"time"
)

func TestHistoryBeginsWithTheFirstRecord(t *testing.T) {
	on := func(month time.Month, day int) time.Time { return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC) }
	today := on(time.June, 18)
	for name, test := range map[string]struct {
		first  time.Time
		months int
		step   int
		want   []time.Time
	}{
		"known for long":            {on(time.January, 5), 3, 1, []time.Time{on(time.April, 1), on(time.May, 1), on(time.June, 1)}},
		"begun in between":          {on(time.May, 9), 3, 1, []time.Time{on(time.May, 9), on(time.June, 1)}},
		"begun on the first of one": {on(time.May, 1), 6, 1, []time.Time{on(time.May, 1), on(time.June, 1)}},
		"begun this month":          {on(time.June, 17), 3, 1, []time.Time{on(time.June, 17)}},
		"begun today":               {today, 6, 1, nil},
		"every second month":        {on(time.January, 5), 5, 2, []time.Time{on(time.February, 1), on(time.April, 1), on(time.June, 1)}},
		"every day":                 {on(time.June, 15), 1, 0, []time.Time{on(time.June, 15), on(time.June, 16), on(time.June, 17)}},
	} {
		if got := Moments(Opens(test.first, today, test.months), today, test.step); !slices.EqualFunc(got, test.want, time.Time.Equal) {
			t.Errorf("%s: got %v, want %v", name, got, test.want)
		}
	}
}
