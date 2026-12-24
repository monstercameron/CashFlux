// SPDX-License-Identifier: MIT

package keep_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/saved"
)

// A new version of the app loads the page again. Before that everything has to be saved, and a window that
// has nothing to save must not hold it up, because the new version may be what it waits for.
func TestSaveAll(t *testing.T) {
	newer := func(d *disk) { d.values[saved.GenerationKey] = "newer"; spoiled["as a checkpoint"](d) }
	for name, c := range map[string]struct {
		do    func(*testing.T, *disk, *window)
		fails bool
		holds string // what is on the device afterwards, or "" for not looking
	}{
		"nothing has changed":     {func(*testing.T, *disk, *window) {}, false, "one"},
		"a change":                {func(t *testing.T, _ *disk, w *window) { w.change(t, "two") }, false, "one two"},
		"one without a command":   {func(t *testing.T, _ *disk, w *window) { w.quietly(t, "two") }, false, "one two"},
		"a change while it saves": {func(t *testing.T, d *disk, w *window) { w.change(t, "two"); d.during = func() { w.change(t, "three") } }, false, "one three two"},
		"a full device":           {func(t *testing.T, d *disk, w *window) { w.change(t, "two"); d.fails = keep.ErrFull }, true, "one"},
		"another window has stopped it": {func(t *testing.T, d *disk, w *window) {
			w.change(t, "two")
			other := open(t, d)
			other.change(t, "three")
			ok(t, other.Save(t.Context()))
		}, true, "one three"},
		"and the person has a copy": {func(t *testing.T, d *disk, w *window) {
			w.change(t, "two")
			other := open(t, d)
			other.change(t, "three")
			ok(t, other.Save(t.Context()))
			if w.Save(t.Context()) == nil {
				t.Fatal("it saves over the other window")
			}
			_, through, err := w.Copy(t.Context())
			ok(t, err)
			w.Copied(through)
		}, false, "one three"},
		"a newer version has saved": {func(t *testing.T, d *disk, w *window) {
			newer(d)
			_ = w.Elsewhere(t.Context())
		}, false, ""},
		"and there are changes": {func(t *testing.T, d *disk, w *window) {
			w.change(t, "two")
			newer(d)
		}, true, ""},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDisk()
			w := open(t, d)
			w.change(t, "one")
			ok(t, w.Save(t.Context()))
			c.do(t, d, w)
			err := w.SaveAll(t.Context())
			if (err != nil) != c.fails {
				t.Errorf("SaveAll = %v", err)
			}
			if w.Unsaved() != c.fails {
				t.Errorf("Unsaved = %v", w.Unsaved())
			}
			if c.holds != "" {
				d.fails = nil
				d.holds(t, c.holds)
			}
		})
	}
}

func TestSaveAllWithoutAHousehold(t *testing.T) {
	d := newDisk()
	fill(t, d)
	spoiled["as a checkpoint"](d)
	w := closed(t, d)
	if err := w.open(t); !errors.Is(err, keep.ErrNewer) {
		t.Fatalf("Open = %v", err)
	}
	ok(t, w.SaveAll(t.Context()))
	if w.Unsaved() {
		t.Error("there is something to save")
	}
}

// Somebody, or something, changes the household with every save.
func TestSaveAllDoesNotGoOnForEver(t *testing.T) {
	d := newDisk()
	w := open(t, d)
	n := 0
	var again func()
	again = func() { n++; w.change(t, string(rune('a'+n))); d.during = again }
	w.change(t, "first")
	d.during = again
	if err := w.SaveAll(t.Context()); !errors.Is(err, keep.ErrUnsaved) || !w.Unsaved() || n != 3 {
		t.Errorf("SaveAll = %v after %d saves", err, n)
	}
	d.during = nil
	ok(t, w.SaveAll(t.Context()))
}

func TestWhenTheCopyWasMade(t *testing.T) {
	d := aged(t)
	w := open(t, d)
	is := func(want time.Time) {
		t.Helper()
		if at, err := w.place.Before(t.Context()); err != nil || !at.Equal(want) {
			t.Errorf("Before = %v, %v, want %v", at, err, want)
		}
	}
	is(time.Time{})
	w.change(t, "two")
	first := w.clock.now
	ok(t, w.Save(t.Context()))
	is(first)
	w.clock.now = first.Add(time.Hour)
	ok(t, w.home.OpenBook(t.Context(), "boat"))
	w.change(t, "three")
	ok(t, w.Save(t.Context()))
	if _, there := d.before(t, "boat"); !there {
		t.Fatal("the other workspace has no copy")
	}
	is(first)

	name := saved.BeforeName(earlier, "boat")
	kept := d.values[name]
	d.values[name] = "{"
	if _, err := w.place.Before(t.Context()); err == nil {
		t.Error("a copy that is no copy: no error")
	}
	d.values[name], d.damaged[name] = kept, true
	if _, err := w.place.Before(t.Context()); !errors.Is(err, errDamaged) {
		t.Errorf("a damaged copy: %v", err)
	}
	d.unread = keep.ErrLocked
	if _, err := w.place.Before(context.Background()); !errors.Is(err, keep.ErrLocked) {
		t.Errorf("while it is locked: %v", err)
	}
}

func TestFromEarlier(t *testing.T) {
	agedDisk := aged(t)
	fromOld := open(t, agedDisk)
	if !fromOld.place.FromEarlier() {
		t.Fatal("an earlier household should report FromEarlier")
	}

	freshDisk := newDisk()
	fresh := open(t, freshDisk)
	if fresh.place.FromEarlier() {
		t.Fatal("a new household should not report FromEarlier")
	}
	fresh.change(t, "saved in current format")
	ok(t, fresh.Save(t.Context()))
	reopened := open(t, freshDisk)
	if reopened.place.FromEarlier() {
		t.Fatal("a household saved in the current format should not report FromEarlier")
	}
}
