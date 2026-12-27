// SPDX-License-Identifier: MIT

package dateutil

import (
	"testing"
	"time"
)

func TestDayZoneKey(t *testing.T) {
	anonWest := time.FixedZone("", -5*3600)
	anonEast := time.FixedZone("", +5*3600)
	namedWest := time.FixedZone("EST", -5*3600)

	tWest := time.Date(2026, time.March, 3, 12, 0, 0, 0, anonWest)
	tEast := time.Date(2026, time.March, 3, 12, 0, 0, 0, anonEast)
	tNamed := time.Date(2026, time.March, 3, 12, 0, 0, 0, namedWest)
	tLaterSameZone := time.Date(2026, time.March, 3, 23, 59, 0, 0, anonWest)
	tNextDay := time.Date(2026, time.March, 4, 0, 1, 0, 0, anonWest)

	if DayZoneKey(tWest) == DayZoneKey(tEast) {
		t.Fatalf("unnamed zones with different offsets collided: %q", DayZoneKey(tWest))
	}
	if DayZoneKey(tWest) == DayZoneKey(tNamed) {
		t.Fatalf("different zone names collided: %q", DayZoneKey(tWest))
	}
	if DayZoneKey(tWest) != DayZoneKey(tLaterSameZone) {
		t.Fatalf("same day and offset differed: %q vs %q", DayZoneKey(tWest), DayZoneKey(tLaterSameZone))
	}
	if DayZoneKey(tWest) == DayZoneKey(tNextDay) {
		t.Fatalf("different calendar days collided: %q", DayZoneKey(tWest))
	}
}
