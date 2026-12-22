// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"testing"
	"time"
)

func TestFlexWallClockUsesLocalCalendarDate(t *testing.T) {
	local := time.Date(2026, time.November, 1, 0, 30, 0, 0, time.FixedZone("Pacific", -7*60*60))
	if got, want := budgetNowAt(local), time.Date(2026, time.November, 1, 0, 30, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("budgetNowAt = %s, want wall-clock date %s", got, want)
	}
}
