// SPDX-License-Identifier: MIT

package prefs

import (
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	for _, raw := range []string{"", "  ", "null", "{}"} {
		if got, err := Parse(raw); err != nil || got.WeekStartWeekday() != Default().WeekStartWeekday() {
			t.Errorf("Parse(%q) = %+v, %v; want the defaults", raw, got, err)
		}
	}
	got, err := Parse(`{"weekStart":"monday","payCycleAnchor":"2026-03-06"}`)
	if err != nil || got.WeekStartWeekday() != time.Monday {
		t.Fatalf("got %+v, %v", got, err)
	}
	if day := got.PayAnchor(); !day.Equal(time.Date(2026, time.March, 6, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("the payday is %v", day)
	}
	if day := Default().PayAnchor(); !day.IsZero() {
		t.Errorf("without a payday: %v", day)
	}
	if _, err := Parse("{"); err == nil {
		t.Error("broken preferences were accepted")
	}
}
