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
		minor    int64
		decimals int
		want     string
	}{
		{0, 2, ""},
		{-100, 2, ""},
		{500000, 2, "5,000"},
		{525075, 2, "5,250.75"},
		{85000, 2, "850"},
		{300000, 0, "300,000"},
		{1250000, 3, "1,250"},
		{1250500, 3, "1,250.500"},
		{5, 3, "0.005"},
	}
	for _, tc := range incomeCases {
		if got := prefsIncomeMajorSummary(tc.minor, tc.decimals); got != tc.want {
			t.Errorf("prefsIncomeMajorSummary(%d, %d) = %q, want %q", tc.minor, tc.decimals, got, tc.want)
		}
	}

	if got := prefsZeroPlaceholder(0); got != "0" {
		t.Errorf("placeholder(0) = %q, want 0", got)
	}
	if got := prefsZeroPlaceholder(2); got != "0.00" {
		t.Errorf("placeholder(2) = %q, want 0.00", got)
	}
	if got := prefsZeroPlaceholder(3); got != "0.000" {
		t.Errorf("placeholder(3) = %q, want 0.000", got)
	}
	if got := prefsMinorPlain(300000, 0); got != "300000" {
		t.Errorf("plain(300000, 0) = %q, want 300000", got)
	}
	if got := prefsMinorPlain(1250500, 3); got != "1250.500" {
		t.Errorf("plain(1250500, 3) = %q, want 1250.500", got)
	}

	if got := prefsBenchmarkSummary(0); got != "" {
		t.Fatalf("0 apr = %q, want empty", got)
	}
	if got := prefsBenchmarkSummary(4.5); got != "4.5% APR" {
		t.Fatalf("4.5 apr = %q, want 4.5%% APR", got)
	}
}
