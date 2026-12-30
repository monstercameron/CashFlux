// SPDX-License-Identifier: MIT

package keep_test

import (
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// fiveSaves has a save for each of five changes, and names the one whose record is gone.
func fiveSaves(t *testing.T) (d *disk, gone string) {
	t.Helper()
	d = newDisk()
	w := open(t, d)
	for i, name := range []string{"begin", "a", "b", "c", "d", "e"} {
		before := maps.Clone(d.values)
		w.change(t, name)
		ok(t, w.Save(t.Context()))
		for key := range d.values {
			if _, was := before[key]; !was && i == 2 && strings.HasSuffix(key, ":batch") {
				gone = key
			}
		}
	}
	if gone == "" {
		t.Fatal("there is no journal")
	}
	return d, gone
}

// The device lost a part of what was saved. The app says so before it shows the household, and how many saves are gone.
// Until the person has chosen, nothing on the device changes, whatever the window does.
func TestMissingChangesAreAskedAbout(t *testing.T) {
	d, gone := fiveSaves(t)
	delete(d.values, gone)
	before := maps.Clone(d.values)
	w := closed(t, d)
	asks := settings.SavingStatus{State: settings.SavingUnopened, Trouble: settings.TroubleMissing, Missing: 4, Copied: true}
	try := func(*testing.T) error { return w.Try(t.Context()) }
	for i, act := range []func(*testing.T) error{w.open, try, try} {
		if err := act(t); !errors.Is(err, keep.ErrMissing) {
			t.Fatalf("time %d = %v", i+1, err)
		}
		w.is(t, asks)
		w.shows(t, "")
	}
	if err := w.Save(t.Context()); !errors.Is(err, keep.ErrUnsaved) {
		t.Errorf("Save = %v", err)
	}
	ok(t, w.Elsewhere(t.Context()))
	if err := w.StartOver(t.Context()); !errors.Is(err, keep.ErrClosed) {
		t.Errorf("StartOver = %v", err)
	}
	file, err := w.Rescue(t.Context())
	ok(t, err)
	for _, name := range []string{`e\"`, "begin"} {
		if !strings.Contains(string(file.Data), name) {
			t.Errorf("the file has nothing of %s", name)
		}
	}
	if !maps.Equal(before, d.values) {
		t.Fatal("something was written before anybody chose")
	}

	ok(t, w.OpenRest(t.Context()))
	w.shows(t, "a begin")
	w.clock.ring(t)
	w.is(t, settings.SavingStatus{Copied: true})
	d.holds(t, "a begin")
	if d.copies() != 1 {
		t.Errorf("%d copies of what was there", d.copies())
	}
	open(t, d).shows(t, "a begin")
	if err := w.OpenRest(t.Context()); !errors.Is(err, keep.ErrClosed) {
		t.Errorf("once more = %v", err)
	}
}

// The device loses it while the household is open in a window that still has everything. That window does not put
// what is left in place of what it shows, unless the person says so twice.
func TestAWindowKeepsWhatTheDeviceLost(t *testing.T) {
	d, gone := fiveSaves(t)
	w := open(t, d)
	other := open(t, d)
	other.change(t, "f")
	ok(t, other.Save(t.Context()))
	record := d.values[gone]
	delete(d.values, gone)
	if err := w.Elsewhere(t.Context()); !errors.Is(err, keep.ErrUnsaved) {
		t.Errorf("Elsewhere = %v", err)
	}
	w.shows(t, "a b begin c d e")
	if w.Status().State != settings.SavingStopped {
		t.Errorf("the status is %+v", w.Status())
	}
	ok(t, w.OpenSaved(t.Context(), true))
	w.shows(t, "a b begin c d e")
	if now := w.Status(); now.Trouble != settings.TroubleMissing || now.Missing != 5 {
		t.Errorf("the status is %+v", now)
	}
	d.values[gone] = record // the device hands it out again
	ok(t, w.Try(t.Context()))
	w.shows(t, "a b begin c d e f")
}
