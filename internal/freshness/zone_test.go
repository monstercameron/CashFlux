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
		zone      string
		day, hour int
		want      bool
	}{
		{"America/New_York", 19, 0, false}, {"America/New_York", 19, 22, false}, {"America/New_York", 20, 0, true},
		{"Pacific/Auckland", 19, 23, false}, {"Pacific/Auckland", 20, 1, true},
		{"UTC", 19, 23, false}, {"UTC", 20, 0, true},
	} {
		zone, err := time.LoadLocation(tt.zone)
		if err != nil {
			t.Fatal(err)
		}
		at := time.Date(2026, time.March, tt.day, tt.hour, 30, 0, 0, zone)
		// Confirmed at a moment of the 6th there, which can be another day in UTC.
		moment := acct(domain.TypeCreditCard, time.Date(2026, time.March, 6, 21, 0, 0, 0, zone))
		for what, account := range map[string]domain.Account{"snoozed": snoozed, "confirmed on a day": confirmed, "confirmed at a moment": moment} {
			if got := IsStale(account, DefaultWindows(), at); got != tt.want {
				t.Errorf("%s: stale at %v = %v, want %v", what, at, got, tt.want)
			}
		}
	}
}
