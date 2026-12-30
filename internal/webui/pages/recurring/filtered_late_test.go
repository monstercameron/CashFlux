// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"testing"
)

func TestFilteredPageStillShowsLateAttention(t *testing.T) {
	app := household(t, 2_000_00, bills()...)
	s := open(t, app, "/recurring?kind=income")
	s.WaitFor("late headline", has(s, "1 bill is late."))
	if !has(s, "City Power")() {
		t.Fatalf("filtered ?kind=income hid late attention row 'City Power': %s", s.Text())
	}
}
