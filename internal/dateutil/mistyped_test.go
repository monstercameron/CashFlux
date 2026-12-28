// SPDX-License-Identifier: MIT

package dateutil

import (
	"testing"
	"time"
)

func TestMistyped(t *testing.T) {
	for year, want := range map[int]bool{-1: true, 202: true, 1899: true, 1900: false, 2026: false, 2200: false, 2201: true, 20266: true} {
		if got := Mistyped(time.Date(year, 6, 15, 0, 0, 0, 0, time.UTC)); got != want {
			t.Errorf("%d: %v", year, got)
		}
	}
	if Mistyped(time.Time{}) {
		t.Error("no day is mistyped")
	}
}
