// SPDX-License-Identifier: MIT

package routines_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

// The pages are told of a new day once, and not before what is due on it is booked. That holds over midnight, after
// a sleep, for somebody who comes back before the next look at the clock, and in every window.
func TestThePagesHearOfANewDayOnce(t *testing.T) {
	told := func(t *testing.T, name string, w *window, want ...string) {
		t.Helper()
		if !slices.Equal(w.days, want) {
			t.Errorf("%s: told of %q, want %q", name, w.days, want)
		}
	}
	due := func(t *testing.T) (*computer, *window, int) {
		t.Helper()
		c := newComputer()
		w := c.window(t)
		w.household(t)
		w.bill(t, "Rent", "checking", date(10))
		w.pass(time.Minute)
		w.days = nil
		return c, w, len(w.rows())
	}
	on := func(day string, payments int) string { return fmt.Sprint(day, ", ", payments) }

	c, w, before := due(t)
	c.pass(2*time.Hour + 30*time.Minute)
	told(t, "the same evening", w)
	c.pass(3 * time.Hour)
	told(t, "over midnight", w, on("Mar 10", before+1))
	c.pass(20 * time.Hour)
	told(t, "the rest of the day", w, on("Mar 10", before+1))
	c.sleep(5 * day)
	told(t, "after a sleep", w, on("Mar 10", before+1), on("Mar 15", before+1))

	c, w, before = due(t)
	c.now = c.now.Add(day)
	w.own.Wake()
	w.own.Wake()
	c.pass(2 * time.Second) // long before the next look at the clock
	told(t, "somebody comes back", w, on("Mar 10", before+1))
	c.pass(10 * time.Minute)
	told(t, "somebody has come back", w, on("Mar 10", before+1))

	c, w, _ = due(t)
	other := c.window(t)
	c.pass(time.Minute)
	w.days, other.days = nil, nil
	c.sleep(day)
	if len(w.days) != 1 || len(other.days) != 1 {
		t.Errorf("two windows: told of %q and %q", w.days, other.days)
	}

	for name, block := range map[string]func(*window){
		"locked":                    func(w *window) { w.locked = true },
		"another window is at work": func(w *window) { w.alone = errors.New("no answer") },
	} {
		c, w, before = due(t)
		block(w)
		c.sleep(day)
		c.pass(time.Hour)
		told(t, name, w, on("Mar 10", before))
	}
}
