// SPDX-License-Identifier: MIT

package keep_test

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
)

// A window that follows treats what the other one did like any other change: a form that is open on a
// record which changed says so, and undo takes back only what is still as it was left.
func TestEditingAndUndoInAWindowThatFollowed(t *testing.T) {
	d := newDisk()
	windows := [2]*window{open(t, d), open(t, d)}
	var area [2]*apphost.Host
	for i, w := range windows {
		host, err := apphost.New(w.app, apphost.Options{Observers: []kernel.Observer{w.Keeper}})
		ok(t, err)
		area[i] = host
	}
	pass := func(from, to int) {
		t.Helper()
		windows[from].clock.ring(t)
		ok(t, windows[to].Elsewhere(t.Context()))
	}
	row := func(window int, id string) events.Row {
		t.Helper()
		page, err := area[window].Events.Page(t.Context())
		ok(t, err)
		for _, each := range page.Events {
			if each.ID == id {
				return each
			}
		}
		t.Fatalf("window %d does not show %s", window, id)
		return events.Row{}
	}
	rename := func(window int, opened events.Row, name string) (kernel.Receipt, error) {
		opened.Name = name
		saved, err := area[window].Events.Edit(t.Context(), events.Edit{Draft: opened.Draft, Stamp: opened.Stamp})
		return saved.Receipt, err
	}
	for _, id := range []string{"trip", "kitchen", "garden"} {
		_, err := area[0].Events.Add(t.Context(), events.Draft{ID: id, Name: id, FirstDay: time.Date(2026, 5, 4, 0, 0, 0, 0, time.UTC)})
		ok(t, err)
	}
	pass(0, 1)

	trip, kitchen := row(1, "trip"), row(1, "kitchen") // two forms are open here
	mineTrip, err := rename(1, trip, "Trip in window two")
	ok(t, err)
	mineKitchen, err := rename(1, kitchen, "Kitchen in window two")
	ok(t, err)
	pass(1, 0)

	trip = row(1, "trip")
	before := row(1, "garden")
	_, err = rename(0, row(0, "trip"), "Trip in window one")
	ok(t, err)
	pass(0, 1)
	if got := row(1, "trip").Name; got != "Trip in window one" {
		t.Errorf("the window that followed shows %q", got)
	}

	if _, err := rename(1, trip, "Too late"); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("a form on a record that changed elsewhere: %v", err)
	}
	if _, err := area[1].Kernel.Undo(t.Context(), mineTrip); err == nil {
		t.Error("undo takes back what the other window wrote")
	}
	if got := row(1, "trip").Name; got != "Trip in window one" {
		t.Errorf("the trip is now %q", got)
	}
	if _, err := area[1].Kernel.Undo(t.Context(), mineKitchen); err != nil {
		t.Errorf("undo of what nobody else touched: %v", err)
	}
	_, err = rename(1, before, "Garden again") // its form was open before the window followed
	ok(t, err)
	pass(1, 0)
	if got := row(0, "garden").Name; got != "Garden again" {
		t.Errorf("the first window shows %q", got)
	}
}
