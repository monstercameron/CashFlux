// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"testing"
	"time"
)

// With text twice as large there is room for fewer days, and the first ones that stay are apart.
func TestLargeTextHasRoomForFewerDays(t *testing.T) {
	first, last := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	all := thinned(calendar(first, last, func(d time.Time) float64 { return d.Sub(first).Hours() / last.Sub(first).Hours() }))
	few := thinnedFor(all, 2)
	if len(few) < 2 || len(few) >= len(all) {
		t.Fatalf("%d of %d days", len(few), len(all))
	}
	for i := range few[1:] {
		if few[i+1].at-few[i].at < 2*apart {
			t.Errorf("%s and %s stand %.2f apart", few[i].text, few[i+1].text, few[i+1].at-few[i].at)
		}
	}
}

// Under five years of paying off debt "2028", "2030" and "2032" ran into each other.
func TestLargeYearsStandApart(t *testing.T) {
	first, last := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC), time.Date(2032, 4, 22, 0, 0, 0, 0, time.UTC)
	all := thinned(calendar(first, last, func(d time.Time) float64 { return d.Sub(first).Hours() / last.Sub(first).Hours() }))
	if len(all) != 3 {
		t.Fatalf("%d years with letters of the usual size", len(all))
	}
	few := thinnedFor(all, 2)
	if len(few) != 2 || few[0].text != "2028" || few[1].text != "2032" {
		t.Errorf("large letters: %+v", few)
	}
}
