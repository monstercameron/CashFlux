// SPDX-License-Identifier: MIT

package app

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/prefs"
)

func TestPrefsModelHelpers(t *testing.T) {
	if got := prefsWeekStartKey(prefs.WeekMonday); got != "settings.monday" {
		t.Fatalf("monday key = %q", got)
	}
	if got := prefsWeekStartKey(prefs.WeekSaturday); got != "settings.saturday" {
		t.Fatalf("saturday key = %q", got)
	}
	if got := prefsWeekStartKey(prefs.WeekSunday); got != "settings.sunday" {
		t.Fatalf("sunday key = %q", got)
	}

	dateCases := map[prefs.DateStyle]string{
		prefs.DateISO:  "2026-06-05",
		prefs.DateUS:   "06/05/2026",
		prefs.DateEU:   "05/06/2026",
		prefs.DateLong: "Jun 5, 2026",
	}
	for ds, want := range dateCases {
		if got := prefsDateStyleExample(ds); got != want {
			t.Errorf("prefsDateStyleExample(%q) = %q, want %q", ds, got, want)
		}
	}

	incomeCases := []struct {
		minor int64
		want  string
	}{
		{0, ""},
		{-100, ""},
		{500000, "5,000"},
		{525075, "5,250.75"},
		{85000, "850"},
	}
	for _, tc := range incomeCases {
		if got := prefsIncomeMajorSummary(tc.minor); got != tc.want {
			t.Errorf("prefsIncomeMajorSummary(%d) = %q, want %q", tc.minor, got, tc.want)
		}
	}

	if got := prefsBenchmarkSummary(0); got != "" {
		t.Fatalf("0 apr = %q, want empty", got)
	}
	if got := prefsBenchmarkSummary(4.5); got != "4.5% APR" {
		t.Fatalf("4.5 apr = %q, want 4.5%% APR", got)
	}
}
