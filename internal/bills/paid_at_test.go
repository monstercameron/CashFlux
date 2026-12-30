// SPDX-License-Identifier: MIT

package bills

import (
	"testing"
	"time"
)

func TestPaidAt(t *testing.T) {
	chicago := time.FixedZone("CST", -6*60*60)
	now := time.Date(2026, 3, 20, 21, 30, 0, 0, chicago) // the 21st in UTC
	day := func(year int, month time.Month, d int) time.Time {
		return time.Date(year, month, d, 0, 0, 0, 0, time.UTC)
	}
	for name, c := range map[string]struct{ day, want time.Time }{
		"today":          {day(2026, 3, 20), now},
		"an earlier day": {day(2026, 3, 18), time.Date(2026, 3, 18, 12, 0, 0, 0, chicago)},
		"a day to come":  {day(2026, 3, 25), time.Date(2026, 3, 25, 12, 0, 0, 0, chicago)},
		// A time below zero says that a due date was skipped.
		"before 1970": {day(1969, 12, 31), now},
	} {
		if got := PaidAt(now, c.day); !got.Equal(c.want) || got.Unix() <= 0 {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
