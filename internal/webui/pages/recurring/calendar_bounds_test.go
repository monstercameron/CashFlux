// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"testing"
)

func TestCalendarFarMonthAndDayFallBack(t *testing.T) {
	for _, tc := range []struct {
		name string
		path string
		want string
	}{
		{"far future month", "/recurring?view=calendar&month=2030-01", "March 2026"},
		{"past max day param", "/recurring?view=calendar&day=9999-12-31", "March 2026"},
		{"zero year day param", "/recurring?view=calendar&day=0001-01-01", "March 2026"},
		{"month just past 800 days", "/recurring?view=calendar&month=2028-05", "March 2026"},
		{"valid month near 800-day limit whose 42-day grid crosses limit", "/recurring?view=calendar&month=2028-04", "April 2028"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := household(t, 2_000_00, bills()...)
			s := open(t, app, tc.path)
			s.WaitFor("calendar loaded", has(s, tc.want))
			if has(s, "This could not be loaded")() {
				t.Fatalf("%s crashed into load error", tc.path)
			}
		})
	}
}
