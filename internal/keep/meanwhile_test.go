// SPDX-License-Identifier: MIT

package keep_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/saved"
)

// While another household is put in place of the open one, the window waits for the browser. What is entered
// then stays with the household it was entered in, on a device that has saved it before and on one that has not.
func TestAChangeWhileAnotherHouseholdOpens(t *testing.T) {
	for name, savedBefore := range map[string]bool{"saved before": true, "never saved": false} {
		t.Run(name, func(t *testing.T) {
			d := newDisk()
			w := open(t, d)
			w.change(t, "one")
			if savedBefore {
				w.clock.ring(t)
			}
			d.during = func() { w.change(t, "two") }
			ok(t, w.home.AddBook(t.Context(), "boat", "Boat"))
			w.shows(t, "")
			d.holds(t, "")
			w.change(t, "sail")
			w.clock.ring(t)
			d.holds(t, "sail")

			first := "default"
			ok(t, w.home.OpenBook(t.Context(), first))
			w.shows(t, "one two")
			d.holds(t, "one two")
			w.change(t, "three")
			ok(t, w.Save(t.Context()))
			d.holds(t, "one three two")
			w.is(t, settings.SavingStatus{})
		})
	}
}

// Somebody who does not stop entering things keeps the household that is open, and it goes on being saved.
func TestAHouseholdThatNeverRestsStaysOpen(t *testing.T) {
	d := newDisk()
	w := open(t, d)
	w.change(t, "a")
	var again func()
	again = func() { w.change(t, "a"+string(rune('a'+d.writes))); d.during = again }
	d.during = again
	if err := w.home.AddBook(t.Context(), "boat", "Boat"); err == nil {
		t.Fatal("it opened another household over changes that nobody has kept")
	}
	d.during = nil
	ds, err := w.app.Store().Snapshot()
	ok(t, err)
	want := names(ds.Events)
	if list, err := w.place.Get(saved.WorkspacesKey); err != nil || list != "" {
		t.Errorf("the workspaces are %q, %v", list, err)
	}
	ok(t, w.Save(t.Context()))
	d.holds(t, want)
}
