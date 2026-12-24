// SPDX-License-Identifier: MIT

package keep_test

import (
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/saved"
)

// beside returns how many records lie beside the household.
func (d *disk) beside() int {
	n := 0
	for name := range d.values {
		if strings.HasPrefix(name, saved.RecordPrefix) {
			n++
		}
	}
	return n
}

func (w *window) add(t *testing.T, from, to int) string {
	t.Helper()
	var all []string
	for i := from; i < to; i++ {
		all = append(all, fmt.Sprintf("e%04d", i))
		w.quietly(t, all[len(all)-1])
	}
	ok(t, w.Save(t.Context()))
	return strings.Join(all, " ")
}

func TestASaveWritesOnlyWhatChanged(t *testing.T) {
	d := newDisk()
	w := open(t, d)
	w.change(t, "one")
	ok(t, w.Save(t.Context()))
	whole, generation := d.values[saved.DatasetKey], d.values[saved.GenerationKey]
	for i, name := range []string{"three", "two"} {
		w.change(t, name)
		ok(t, w.Save(t.Context()))
		if d.values[saved.DatasetKey] != whole {
			t.Fatal("the whole household is written")
		}
		if d.values[saved.GenerationKey] == generation {
			t.Error("another window cannot tell that something has changed")
		}
		if got := d.beside(); got != 2*(i+1) {
			t.Errorf("%d records lie beside it after %d changes", got, i+1)
		}
	}
	w.is(t, settings.SavingStatus{})
	d.holds(t, "one three two")

	next := open(t, d)
	next.shows(t, "one three two")
	next.change(t, "four")
	ok(t, next.Save(t.Context()))
	if d.values[saved.DatasetKey] != whole {
		t.Error("a window that has just opened writes the whole household")
	}
	ok(t, w.Elsewhere(t.Context()))
	w.shows(t, "four one three two")

	// What was taken back before it was saved is not written.
	writes := d.writes
	w.change(t, "five")
	_, err := w.app.Store().DeleteEvent("five")
	ok(t, err)
	ok(t, w.Save(t.Context()))
	if d.writes != writes {
		t.Error("nothing has changed, and something was written")
	}
	w.is(t, settings.SavingStatus{})
}

// Two windows save at the same time. The second one finds out, although it does not read the household.
func TestChangesAreNotAddedToAnotherWindowsHousehold(t *testing.T) {
	d := newDisk()
	first := open(t, d)
	first.change(t, "one")
	ok(t, first.Save(t.Context()))
	w, other := open(t, d), open(t, d)
	w.change(t, "two")
	d.during = func() {
		other.change(t, "three")
		ok(t, other.Save(t.Context()))
	}
	if w.Save(t.Context()) == nil {
		t.Fatal("it says that it is saved")
	}
	w.is(t, settings.SavingStatus{State: settings.SavingStopped, Unsaved: 1})
	d.holds(t, "one three")
}

func TestManyChangesAreWrittenWhole(t *testing.T) {
	d := newDisk()
	w := open(t, d)
	first := w.add(t, 0, 1)
	more := w.add(t, 1, 1100)
	if got := d.beside(); got != 0 {
		t.Errorf("%d records lie beside the household", got)
	}
	d.holds(t, first+" "+more)
}

func TestTidy(t *testing.T) {
	d := newDisk()
	w := open(t, d)
	ok(t, w.Tidy(t.Context()))
	all := w.add(t, 0, 1)
	all += " " + w.add(t, 1, 100)
	before := d.values[saved.DatasetKey]
	ok(t, w.Tidy(t.Context()))
	if d.values[saved.DatasetKey] != before || d.beside() == 0 {
		t.Error("the household is written whole for a few changes")
	}
	all += " " + w.add(t, 100, 200)
	d.fails = errDamaged
	if w.Tidy(t.Context()) == nil {
		t.Error("it says that it worked")
	}
	w.is(t, settings.SavingStatus{Copied: true})
	d.holds(t, all)
	d.fails = nil
	ok(t, w.Tidy(t.Context()))
	if d.values[saved.DatasetKey] == before || d.beside() != 0 {
		t.Errorf("%d records still lie beside it", d.beside())
	}
	d.holds(t, all)
	w.change(t, "last")
	ok(t, w.Save(t.Context()))
	d.holds(t, all+" last")
	if d.beside() != 2 {
		t.Error("the next save writes the whole household")
	}
}

// Nothing is added to changes that cannot be followed. The window has all of them and writes them whole.
func TestChangesBesideADamagedOne(t *testing.T) {
	d := newDisk()
	w := open(t, d)
	w.change(t, "one")
	ok(t, w.Save(t.Context()))
	w.change(t, "two")
	ok(t, w.Save(t.Context()))
	place := keep.NewPlace(d, nil)
	if added, err := place.Add(nil); added || !errors.Is(err, keep.ErrClosed) {
		t.Errorf("before it was opened: %v, %v", added, err)
	}
	seen, err := place.Open(t.Context())
	ok(t, err)
	d.unread = errDamaged
	place.Take(seen)
	if added, err := place.Add(nil); added || !errors.Is(err, errDamaged) {
		t.Errorf("without knowing what is there: %v, %v", added, err)
	}
	d.unread = nil
	for name := range d.values {
		if strings.HasPrefix(name, saved.RecordPrefix) {
			d.damaged[name] = true
		}
	}
	before := maps.Clone(d.values)
	if added, err := place.Add(nil); added || err != nil {
		t.Errorf("beside a damaged one: %v, %v", added, err)
	}
	if !maps.Equal(before, d.values) {
		t.Error("something was written")
	}
	ok(t, place.Set(map[string]string{saved.DatasetKey: string(seen.Dataset)}))
	if d.beside() != 0 {
		t.Error("what is damaged is left")
	}
	d.holds(t, "one two")
}

// AddWith writes extra values in the same transaction as the journal records, rejects household keys,
// and leaves both untouched when another window changed an extra value first.
func TestAddWithWritesJournalAndExtraInOneStep(t *testing.T) {
	d := newDisk()
	w := open(t, d)
	w.change(t, "one")
	ok(t, w.Save(t.Context()))
	place := keep.NewPlace(d, nil)
	seen, err := place.Open(t.Context())
	ok(t, err)
	place.Take(seen)
	ok(t, place.Set(map[string]string{saved.DatasetKey: string(seen.Dataset)}))

	const extraKey = "cashflux:websync-unsent:scope-1"
	if _, err := place.Get(extraKey); err != nil {
		t.Fatal(err)
	}
	if added, err := place.AddWith(nil, map[string]string{saved.DatasetKey: "nope"}); added || err == nil {
		t.Fatalf("accepted household key: %v, %v", added, err)
	}
	if added, err := place.AddWith(nil, map[string]string{saved.RecordPrefix + "x": "nope"}); added || err == nil {
		t.Fatalf("accepted journal key: %v, %v", added, err)
	}
	if added, err := place.AddWith(nil, map[string]string{extraKey: "v1"}); added || err != nil {
		t.Fatalf("empty changes with extra values: %v, %v", added, err)
	}

	cursor, err := w.app.Store().ChangeCursor()
	ok(t, err)
	w.change(t, "two")
	nextCursor, changes, err := w.app.Store().ChangesSince(cursor)
	ok(t, err)
	// Simulate another window updating extraKey after Get.
	d.values[extraKey] = "other"
	before := maps.Clone(d.values)
	writes := d.writes
	if added, err := place.AddWith(changes, map[string]string{extraKey: "v1"}); added || err == nil {
		t.Fatalf("expected conflict on extra value: %v, %v", added, err)
	}
	if d.writes != writes || !maps.Equal(before, d.values) {
		t.Fatal("disk changed despite extra value conflict")
	}

	// Re-read extraKey and commit journal + extraKey in one Disk.Write.
	got, err := place.Get(extraKey)
	ok(t, err)
	if got != "other" {
		t.Fatalf("got %q, want other", got)
	}
	writes = d.writes
	added, err := place.AddWith(changes, map[string]string{extraKey: "v2"})
	ok(t, err)
	if !added || d.writes != writes+1 || d.values[extraKey] != "v2" {
		t.Fatalf("added=%v writes=%d (want %d) extra=%q", added, d.writes, writes+1, d.values[extraKey])
	}
	// A follow-up AddWith sees v2 in p.others without needing another Get.
	w.change(t, "three")
	_, changes3, err := w.app.Store().ChangesSince(nextCursor)
	ok(t, err)
	added, err = place.AddWith(changes3, map[string]string{extraKey: "v3"})
	ok(t, err)
	if !added || d.values[extraKey] != "v3" {
		t.Fatalf("second AddWith failed: added=%v extra=%q", added, d.values[extraKey])
	}
}
