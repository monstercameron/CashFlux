// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"
	"time"
	_ "time/tzdata" // some machines have no time zones of their own
)

// In Chile the clocks go forward at midnight, so the day a payment comes back begins at one (#721).
func TestAWeekEndsWithItsDayAlsoWithoutAMidnight(t *testing.T) {
	santiago, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Fatal(err)
	}
	f, api := household(t)
	f.Clock.Set(time.Date(2026, time.August, 30, 12, 0, 0, 0, santiago))
	before := review(t, api, everything).Count
	done(t)(api.Snooze(t.Context(), refs(t, api, "whole-4")))
	f.Clock.Set(time.Date(2026, time.September, 5, 23, 30, 0, 0, santiago))
	same(t, "the evening before", review(t, api, everything).Count, before-1)
	f.Clock.Set(time.Date(2026, time.September, 6, 1, 0, 0, 0, santiago))
	same(t, "on the day", review(t, api, everything).Count, before)
}
