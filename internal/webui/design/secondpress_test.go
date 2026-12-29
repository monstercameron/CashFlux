// SPDX-License-Identifier: MIT

package design

import (
	"testing"
	"time"
)

type thing string

func (c thing) same(other pressed) bool { return c == other }

func TestASecondPressHitsNothingElse(t *testing.T) {
	const start = time.Minute
	for name, c := range map[string]struct {
		after time.Duration
		x, y  float64
		on    thing
		stops bool
	}{
		"twice, and a button came there":   {130 * time.Millisecond, 103, 196, "Transactions", true},
		"a slow double tap":                {400 * time.Millisecond, 100, 200, "Transactions", true},
		"the same button again":            {130 * time.Millisecond, 100, 200, "Joint Checking", false},
		"something else at another place":  {130 * time.Millisecond, 100, 260, "Transactions", false},
		"after a look at what has come up": {700 * time.Millisecond, 100, 200, "Transactions", false},
	} {
		var p presses
		if p.second(start, 100, 200, thing("Joint Checking"), true) {
			t.Fatalf("%s: the first press does nothing", name)
		}
		// The button of the mouse goes down before the press counts, and is not remembered.
		if down, up := p.second(start+c.after, c.x, c.y, c.on, false), p.second(start+c.after, c.x, c.y, c.on, true); down != c.stops || up != c.stops {
			t.Errorf("%s: stopped %t and %t", name, down, up)
		}
	}
}
