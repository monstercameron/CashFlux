// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
)

// The table of Transactions at 200 % text, from 499 to 1229 pixels. Shift+Tab came to a button that began at 364.
func TestAControlThatIsCutOffIsBroughtIntoSight(t *testing.T) {
	table := h.Rect{Left: 499, Width: 730}
	for _, c := range []struct {
		name        string
		left, width float64
		want        bool
	}{
		{"half of it left of the table", 364, 261, true},
		{"half of it right of the table", 1100, 261, true},
		{"all of it in sight", 736, 100, false},
		{"at the edge, and rounded", 498.6, 100, false},
		{"wider than the table", 364, 900, false},
	} {
		if got := cutOff(h.Rect{Left: c.left, Width: c.width}, table); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
