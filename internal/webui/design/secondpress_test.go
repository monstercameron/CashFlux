// SPDX-License-Identifier: MIT

package design

import (
	"testing"
	"time"
)

type thing string

func (c thing) same(other pressed) bool { return c == other }
func (c thing) gone() bool              { return c == "Archive" }
func (c thing) writes() bool            { return c == "Name" }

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

func TestASecondEnterHitsNothingElse(t *testing.T) {
	const start = time.Minute
	for name, c := range map[string]struct {
		first, then thing
		key         string
		after       time.Duration
		stops       bool
	}{
		"twice, and the next account has the focus": {"Archive", "Joint Checking", "Enter", 130 * time.Millisecond, true},
		"with the space bar":                        {"Archive", "Joint Checking", " ", 130 * time.Millisecond, true},
		"after a look at what has come up":          {"Archive", "Joint Checking", "Enter", 700 * time.Millisecond, false},
		"the same button drawn anew":                {"Archive", "Archive", "Enter", 130 * time.Millisecond, false},
		"a menu whose button is still there":        {"More", "Edit", "Enter", 130 * time.Millisecond, false},
		"a space in a text":                         {"Archive", "Name", " ", 130 * time.Millisecond, false},
	} {
		var p keyPresses
		if p.second("Enter", start, c.first) {
			t.Fatalf("%s: the first press does nothing", name)
		}
		if got := p.second(c.key, start+c.after, c.then); got != c.stops {
			t.Errorf("%s: stopped %t", name, got)
		}
	}
	var p keyPresses
	p.second("Enter", start, thing("Archive"))
	p.second("ArrowDown", start+50*time.Millisecond, thing("Joint Checking"))
	if p.second("Enter", start+130*time.Millisecond, thing("Joint Savings")) {
		t.Error("a line that somebody went to does not open")
	}
}

func TestMightBeSecondSkipsFarPresses(t *testing.T) {
	var p presses
	if p.mightBeSecond(100, 200) {
		t.Fatal("mightBeSecond should be false before any press is recorded")
	}
	p.second(time.Minute, 100, 200, thing("Joint Checking"), true)
	if !p.mightBeSecond(110, 208) {
		t.Fatal("mightBeSecond should be true within sameSpot of the last press")
	}
	if p.mightBeSecond(100, 250) {
		t.Fatal("mightBeSecond should be false outside sameSpot of the last press")
	}
}
