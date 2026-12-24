// SPDX-License-Identifier: MIT

package freshness

import (
	"testing"
	"time"
	_ "time/tzdata" // some machines have no time zones of their own

	"github.com/monstercameron/CashFlux/internal/domain"
)

// A reminder comes back, and a balance turns old, when the day begins where the person is (#719).
func TestDaysBeginWhereThePersonIs(t *testing.T) {
	twentieth := time.Date(2026, time.March, 20, 0, 0, 0, 0, time.UTC)
	snoozed := acct(domain.TypeCreditCard, time.Time{})
	snoozed.FreshnessSnoozeUntil = twentieth
	confirmed := acct(domain.TypeCreditCard, twentieth.AddDate(0, 0, -14))
	for _, tt := range []struct {
		zone          string
		day, hour     int
		confirmedHour int
		want          bool
	}{
		{"America/New_York", 19, 0, 21, false}, {"America/New_York", 19, 22, 21, false}, {"America/New_York", 20, 0, 21, true},
		{"Pacific/Auckland", 19, 23, 1, false}, {"Pacific/Auckland", 20, 1, 1, true},
		{"UTC", 19, 23, 21, false}, {"UTC", 20, 0, 21, true},
	} {
		zone, err := time.LoadLocation(tt.zone)
		if err != nil {
			t.Fatal(err)
		}
		at := time.Date(2026, time.March, tt.day, tt.hour, 30, 0, 0, zone)
		// Confirmed at a moment of the 6th there, which is the next UTC day west of UTC (21:00 NY)
		// and the previous UTC day east of UTC (01:00 Auckland).
		moment := acct(domain.TypeCreditCard, time.Date(2026, time.March, 6, tt.confirmedHour, 0, 0, 0, zone))
		momentUTC := acct(domain.TypeCreditCard, time.Date(2026, time.March, 6, tt.confirmedHour, 0, 0, 0, zone).UTC())
		wantDays := 13
		if tt.day == 20 {
			wantDays = 14
		}
		for what, account := range map[string]domain.Account{
			"snoozed":               snoozed,
			"confirmed on a day":    confirmed,
			"confirmed at a moment": moment,
			"confirmed in UTC":      momentUTC,
		} {
			if got := IsStale(account, DefaultWindows(), at); got != tt.want {
				t.Errorf("%s: stale at %v = %v, want %v", what, at, got, tt.want)
			}
			if what != "snoozed" {
				if got := DaysSinceUpdate(account, at); got != wantDays {
					t.Errorf("%s: days since update at %v = %d, want %d", what, at, got, wantDays)
				}
			}
		}
	}
}

// Across a clock change (spring forward and fall back), whole calendar days still decide both
// IsStale and DaysSinceUpdate (#719).
func TestDaysAcrossClockChange(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	// Fall back on Nov 1, 2026 in New York: confirmed Oct 20 (stored day or 22:00 EDT in UTC) -> stale on Nov 3.
	storedDay := acct(domain.TypeCreditCard, time.Date(2026, time.October, 20, 0, 0, 0, 0, time.UTC))
	eveningUTC := acct(domain.TypeCreditCard, time.Date(2026, time.October, 20, 22, 0, 0, 0, ny).UTC())
	for _, tt := range []struct {
		day, hour int
		wantStale bool
		wantDays  int
	}{
		{2, 23, false, 13},
		{3, 0, true, 14},
	} {
		at := time.Date(2026, time.November, tt.day, tt.hour, 30, 0, 0, ny)
		for what, account := range map[string]domain.Account{"stored day": storedDay, "evening in UTC": eveningUTC} {
			if got := IsStale(account, DefaultWindows(), at); got != tt.wantStale {
				t.Errorf("%s at %v: stale = %v, want %v", what, at, got, tt.wantStale)
			}
			if got := DaysSinceUpdate(account, at); got != tt.wantDays {
				t.Errorf("%s at %v: days = %d, want %d", what, at, got, tt.wantDays)
			}
		}
	}
}
