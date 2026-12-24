// SPDX-License-Identifier: MIT

package ai

import (
	"strings"
	"testing"
	"time"
	_ "time/tzdata" // Windows and small images have no zones of their own

	"github.com/monstercameron/CashFlux/internal/backendrpc"
)

// The limit of the server starts again at midnight UTC, which is another hour, and often another day,
// where the household is.
func TestTheLimitSaysWhenItStartsAgain(t *testing.T) {
	for _, c := range []struct {
		zone int // hours from UTC
		now  string
		want string
	}{
		{-5, "2026-12-22T17:00:00-05:00", "from 7:00 PM today."},
		{-5, "2026-12-22T20:00:00-05:00", "from 7:00 PM tomorrow."},
		{0, "2026-12-31T10:00:00Z", "from 12:00 AM tomorrow."},
		{14, "2026-12-22T09:00:00+14:00", "from 2:00 PM today."},
		{14, "2026-12-22T15:00:00+14:00", "from 2:00 PM tomorrow."},
	} {
		now, err := time.Parse(time.RFC3339, c.now)
		if err != nil {
			t.Fatal(err)
		}
		now = now.In(time.FixedZone("home", c.zone*3600))
		for _, message := range []string{backendrpc.DailyRequestsReached, backendrpc.DailyTokensReached} {
			if got := limitMessage(message, now); !strings.HasSuffix(got, c.want) {
				t.Errorf("%s: %q, want %q", c.now, got, c.want)
			}
		}
	}
	// Clocks change at 01:00 UTC in Berlin and at 07:00 UTC in New York, so that the hour is another one
	// on the evening before a change than on the evening after it.
	for _, c := range []struct{ place, now, want string }{
		{"Europe/Berlin", "2026-03-28T12:00:00Z", "from 1:00 AM tomorrow."},
		{"Europe/Berlin", "2026-03-29T12:00:00Z", "from 2:00 AM tomorrow."},
		{"Europe/Berlin", "2026-10-25T00:30:00Z", "from 1:00 AM tomorrow."}, // 02:30, for the first time
		{"Europe/Berlin", "2026-10-24T23:30:00Z", "from 2:00 AM today."},
		{"America/New_York", "2026-03-08T06:30:00Z", "from 8:00 PM today."}, // 01:30, half an hour before
		{"America/New_York", "2026-11-01T05:30:00Z", "from 7:00 PM today."}, // 01:30, for the first time
		{"Asia/Tokyo", "2026-12-22T14:00:00Z", "from 9:00 AM tomorrow."},
		{"Asia/Tokyo", "2026-12-22T16:00:00Z", "from 9:00 AM today."},
	} {
		place, err := time.LoadLocation(c.place)
		if err != nil {
			t.Fatal(err)
		}
		now, err := time.Parse(time.RFC3339, c.now)
		if err != nil {
			t.Fatal(err)
		}
		if got := limitMessage(backendrpc.DailyRequestsReached, now.In(place)); !strings.HasSuffix(got, c.want) {
			t.Errorf("%s in %s: %q, want %q", c.now, c.place, got, c.want)
		}
	}
	if got := limitMessage("ai request is too large", time.Now()); got != "" {
		t.Errorf("another message became %q", got)
	}
}
