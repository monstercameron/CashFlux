// SPDX-License-Identifier: MIT

package keep_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/saved"
)

// assertErasedWindow verifies that w asks no "leave the page?" question and writes nothing more to d.
func assertErasedWindow(t *testing.T, d *disk, w *window, on things) {
	t.Helper()
	writesBefore := d.writes
	if w.Leave() {
		t.Error("Leave() = true after erase; want false")
	}
	if w.Unsaved() {
		t.Error("Unsaved() = true after erase; want false")
	}
	if w.clock.planned != nil {
		t.Error("a save timer is still planned after erase")
	}
	// Further edits, timers, pagehide Save, SaveAll, Tidy, Try, Elsewhere, OpenSaved, StartOver, SaveAgain, Alone, and all Device commands write nothing.
	w.change(t, "after-erase")
	if w.Leave() || w.Unsaved() || w.clock.planned != nil {
		t.Error("an edit after erase re-armed saving or Leave()")
	}
	if err := w.Save(t.Context()); !errors.Is(err, keep.ErrErased) {
		t.Errorf("Save after erase = %v, want ErrErased", err)
	}
	ok(t, w.SaveAll(t.Context()))
	ok(t, w.Tidy(t.Context()))
	if err := w.Try(t.Context()); !errors.Is(err, keep.ErrErased) {
		t.Errorf("Try after erase = %v, want ErrErased", err)
	}
	ok(t, w.Elsewhere(t.Context()))
	if err := w.OpenSaved(t.Context(), true); !errors.Is(err, keep.ErrErased) {
		t.Errorf("OpenSaved after erase = %v, want ErrErased", err)
	}
	if err := w.StartOver(t.Context()); !errors.Is(err, keep.ErrErased) {
		t.Errorf("StartOver after erase = %v, want ErrErased", err)
	}
	if err := w.SaveAgain(t.Context()); !errors.Is(err, keep.ErrErased) {
		t.Errorf("SaveAgain after erase = %v, want ErrErased", err)
	}
	if _, err := w.Open(t.Context(), w.home); !errors.Is(err, keep.ErrErased) {
		t.Errorf("Open after erase = %v, want ErrErased", err)
	}
	ran := false
	if err := w.Alone(t.Context(), func() error { ran = true; return nil }); !errors.Is(err, keep.ErrErased) || ran {
		t.Errorf("Alone after erase = %v (ran=%v), want ErrErased without running do", err, ran)
	}
	if err := w.place.Set(map[string]string{saved.DatasetKey: `{"schemaVersion":3}`}); !errors.Is(err, keep.ErrErased) {
		t.Errorf("Place.Set after erase = %v, want ErrErased", err)
	}
	if wrote, err := w.place.Add(nil); wrote || !errors.Is(err, keep.ErrErased) {
		t.Errorf("Place.Add after erase = %v, %v, want false, ErrErased", wrote, err)
	}
	if err := w.place.StartOver(t.Context(), []byte("{}")); !errors.Is(err, keep.ErrErased) {
		t.Errorf("Place.StartOver after erase = %v, want ErrErased", err)
	}
	if err := w.place.SaveAgain(t.Context(), []byte("{}")); !errors.Is(err, keep.ErrErased) {
		t.Errorf("Place.SaveAgain after erase = %v, want ErrErased", err)
	}
	if err := w.place.ChangeLock(t.Context(), func(map[string]string, string, string) (*saved.LockChange, error) {
		t.Error("ChangeLock prepare ran after erase")
		return nil, nil
	}); !errors.Is(err, keep.ErrErased) {
		t.Errorf("Place.ChangeLock after erase = %v, want ErrErased", err)
	}
	w.writesNothing(t, d, on)
	if d.writes != writesBefore {
		t.Errorf("disk received %d writes after erase, want 0", d.writes-writesBefore)
	}
	if len(d.values) != 0 {
		t.Errorf("disk has keys left after erase: %v", slicesKeys(d.values))
	}
}

func slicesKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// Erasing this device clears it and stops the window from asking "leave the page?" or writing anything
// back via timer, pagehide, journal, backup, or settings.
func TestEraseStopsThisWindowFromWritingBack(t *testing.T) {
	d := newDisk()
	on := fill(t, d)
	w := open(t, d)
	w.change(t, "unsaved-before-erase")
	if !w.Unsaved() || w.clock.planned == nil {
		t.Fatal("window did not arm a save before erase")
	}
	books, err := w.home.Books(t.Context())
	ok(t, err)
	_, err = w.home.Erase(t.Context(), books.List[0].Name)
	ok(t, err)
	if len(d.values) != 0 {
		t.Fatalf("disk not empty right after Erase: %v", slicesKeys(d.values))
	}
	w.is(t, settings.SavingStatus{Copied: true})
	assertErasedWindow(t, d, w, on)
}

// A refused or failed Erase does not stop saving.
func TestFailedEraseDoesNotStopSaving(t *testing.T) {
	d := newDisk()
	w := open(t, d)
	w.change(t, "one")
	ok(t, w.Save(t.Context()))

	if _, err := w.home.Erase(t.Context(), "Wrong Name"); err == nil {
		t.Fatal("Erase with wrong name succeeded")
	}
	w.change(t, "two")
	ok(t, w.Save(t.Context()))
	d.holds(t, "one two")

	books, err := w.home.Books(t.Context())
	ok(t, err)
	d.fails = keep.ErrFull
	if _, err := w.home.Erase(t.Context(), books.List[0].Name); err == nil {
		t.Fatal("Erase with full disk succeeded")
	}
	d.fails = nil
	w.change(t, "three")
	ok(t, w.Save(t.Context()))
	d.holds(t, "one three two")
}

// When erase IS known in a second window (via Stop from the erase marker / storage event / BroadcastChannel),
// it stops for good, cancels timers, clears Leave(), and writes nothing back even with unsaved changes.
func TestKnownEraseStopsSecondWindowWithUnsavedChanges(t *testing.T) {
	d := newDisk()
	on := fill(t, d)
	one, two := open(t, d), open(t, d)
	two.change(t, "unsaved-in-two")
	two.quietly(t, "quiet-in-two")
	if !two.Unsaved() || two.clock.planned == nil {
		t.Fatal("window 2 does not hold unsaved changes")
	}

	books, err := one.home.Books(t.Context())
	ok(t, err)
	_, err = one.home.Erase(t.Context(), books.List[0].Name)
	ok(t, err)

	// Window 2 hears about the erase (storage event / BroadcastChannel).
	two.Stop()
	assertErasedWindow(t, d, two, on)
}

// When saved storage becomes empty WITHOUT this window knowing that somebody erased it (for example, the
// browser evicted storage, or this window slept through an erase and woke up after the marker was gone),
// it writes nothing by itself, warns on closing, shows TroubleGone, and offers Copy and SaveAgain.
func TestEmptyDeviceWithoutKnownEraseAsksInsteadOfStoppingSilently(t *testing.T) {
	cases := map[string]struct {
		unsaved bool
		long    bool
		trigger func(t *testing.T, two *window)
	}{
		"timer save with unsaved changes": {unsaved: true, trigger: func(t *testing.T, two *window) {
			two.clock.ring(t)
		}},
		"pagehide save with unsaved changes": {unsaved: true, trigger: func(t *testing.T, two *window) {
			if err := two.Save(t.Context()); !errors.Is(err, keep.ErrGone) {
				t.Errorf("Save = %v, want ErrGone", err)
			}
		}},
		"SaveAll with unsaved changes": {unsaved: true, trigger: func(t *testing.T, two *window) {
			if err := two.SaveAll(t.Context()); !errors.Is(err, keep.ErrGone) {
				t.Errorf("SaveAll = %v, want ErrGone", err)
			}
		}},
		"Elsewhere with unsaved changes": {unsaved: true, trigger: func(t *testing.T, two *window) {
			if err := two.Elsewhere(t.Context()); !errors.Is(err, keep.ErrGone) {
				t.Errorf("Elsewhere = %v, want ErrGone", err)
			}
		}},
		"Elsewhere without unsaved changes (last copy in memory)": {unsaved: false, trigger: func(t *testing.T, two *window) {
			if err := two.Elsewhere(t.Context()); !errors.Is(err, keep.ErrGone) {
				t.Errorf("Elsewhere = %v, want ErrGone", err)
			}
		}},
		"Tidy with long journal": {unsaved: true, long: true, trigger: func(t *testing.T, two *window) {
			if err := two.Tidy(t.Context()); !errors.Is(err, keep.ErrGone) {
				t.Errorf("Tidy = %v, want ErrGone", err)
			}
		}},
		"setting write beside household then Save": {unsaved: true, trigger: func(t *testing.T, two *window) {
			if _, err := two.home.SetOutside(t.Context(), true); !errors.Is(err, keep.ErrGone) {
				t.Errorf("SetOutside = %v, want ErrGone", err)
			}
			// Setting write already closed the Place; next Save must write nothing and surface TroubleGone.
			two.clock.ring(t)
		}},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			d := newDisk()
			on := fill(t, d)
			one := open(t, d)
			if c.long {
				for i := range saved.JournalLimit {
					one.change(t, fmt.Sprintf("j-%03d", i))
					ok(t, one.Save(t.Context()))
				}
			}
			two := open(t, d)
			if c.unsaved {
				two.change(t, "unsaved-in-two")
				two.quietly(t, "quiet-in-two")
			}

			// Storage becomes empty without notifying window 2 (browser eviction or slept past erase marker).
			clear(d.values)
			writesBefore := d.writes
			c.trigger(t, two)

			// Nothing was written by itself.
			if d.writes != writesBefore || len(d.values) != 0 {
				t.Fatalf("wrote %d times (keys=%v), want 0 writes", d.writes-writesBefore, slicesKeys(d.values))
			}
			// Status clearly reports TroubleGone, Unsaved >= 1, Copied = false, and closing warns.
			got := two.Status()
			if got.State != settings.SavingStopped || got.Trouble != settings.TroubleGone || got.Unsaved < 1 || got.Copied {
				t.Fatalf("Status = %+v, want SavingStopped/TroubleGone/Unsaved>=1/Copied=false", got)
			}
			if two.clock.planned != nil {
				t.Error("a retry timer is still planned in TroubleGone")
			}
			if !two.Unsaved() || !two.Leave() {
				t.Error("closing the window must warn while TroubleGone is not copied")
			}
			// Leave(), Save(), Try(), OpenSaved(), Tidy(), Alone(), and Device commands all write nothing by themselves.
			if err := two.Save(t.Context()); !errors.Is(err, keep.ErrUnsaved) {
				t.Errorf("Save in TroubleGone = %v, want ErrUnsaved", err)
			}
			if err := two.Try(t.Context()); !errors.Is(err, keep.ErrUnsaved) {
				t.Errorf("Try in TroubleGone = %v, want ErrUnsaved", err)
			}
			if err := two.OpenSaved(t.Context(), true); !errors.Is(err, keep.ErrGone) {
				t.Errorf("OpenSaved in TroubleGone = %v, want ErrGone", err)
			}
			ok(t, two.Tidy(t.Context()))
			two.writesNothing(t, d, on)
			if d.writes != writesBefore || len(d.values) != 0 {
				t.Fatalf("background/automatic paths wrote %d times in TroubleGone", d.writes-writesBefore)
			}

			// Person can download a copy (which clears the close warning without writing to disk).
			file, through, err := two.Copy(t.Context())
			ok(t, err)
			if !strings.Contains(string(file.Data), `"one"`) {
				t.Error("downloaded copy is missing the household")
			}
			if c.unsaved && !strings.Contains(string(file.Data), `"unsaved-in-two"`) {
				t.Error("downloaded copy is missing unsaved changes")
			}
			two.Copied(through)
			if two.Leave() || two.Unsaved() {
				t.Error("Leave/Unsaved still true after downloading a copy")
			}
			if d.writes != writesBefore {
				t.Error("Copy wrote to disk")
			}

			// Person chooses "Save it here again": household is saved back and normal saving resumes.
			ok(t, two.SaveAgain(t.Context()))
			two.is(t, settings.SavingStatus{Copied: true})
			two.change(t, "after-save-again")
			two.clock.ring(t)
			fresh := open(t, d)
			ds, err := fresh.app.Store().Snapshot()
			ok(t, err)
			gotNames := names(ds.Events)
			if !strings.Contains(gotNames, "one") || !strings.Contains(gotNames, "after-save-again") {
				t.Errorf("restored household has %q", gotNames)
			}
			if c.unsaved && !strings.Contains(gotNames, "unsaved-in-two") {
				t.Errorf("restored household lost unsaved-in-two: %q", gotNames)
			}
		})
	}
}

// SaveAgain refuses to overwrite if another window wrote a new household onto the device in the meantime.
func TestSaveAgainRefusesWhenDeviceIsNoLongerEmpty(t *testing.T) {
	d := newDisk()
	fill(t, d)
	w := open(t, d)
	w.change(t, "mine")

	// Storage vanished while w was open.
	clear(d.values)
	if err := w.Save(t.Context()); !errors.Is(err, keep.ErrGone) {
		t.Fatalf("Save = %v, want ErrGone", err)
	}

	// Another window opens the empty device and starts a new household before the person clicks SaveAgain.
	other := open(t, d)
	other.change(t, "new-household")
	ok(t, other.Save(t.Context()))
	before := maps.Clone(d.values)

	if err := w.SaveAgain(t.Context()); !errors.Is(err, keep.ErrChanged) {
		t.Fatalf("SaveAgain = %v, want ErrChanged", err)
	}
	if !maps.Equal(before, d.values) {
		t.Error("SaveAgain overwrote what the other window saved")
	}
}

// SaveAgain succeeds when only the household dataset vanished and GenerationKey stayed behind.
func TestSaveAgainSucceedsWhenOnlyDatasetVanishedAndGenerationStayed(t *testing.T) {
	d := newDisk()
	fill(t, d)
	w := open(t, d)
	w.change(t, "kept-in-window")

	// Remove dataset, backup, and head while a non-empty GenerationKey remains (e.g. a setting write
	// left a generation behind without a dataset).
	delete(d.values, saved.DatasetKey)
	delete(d.values, saved.BackupKey)
	delete(d.values, saved.HeadKey)
	d.values[saved.GenerationKey] = "leftover-gen"

	if err := w.Save(t.Context()); !errors.Is(err, keep.ErrGone) {
		t.Fatalf("Save = %v, want ErrGone", err)
	}
	if err := w.SaveAgain(t.Context()); err != nil {
		t.Fatalf("SaveAgain with leftover GenerationKey = %v, want nil", err)
	}
	if d.values[saved.GenerationKey] == "leftover-gen" || d.values[saved.GenerationKey] == "" {
		t.Errorf("SaveAgain did not replace leftover GenerationKey: %q", d.values[saved.GenerationKey])
	}
	fresh := open(t, d)
	ds, err := fresh.app.Store().Snapshot()
	ok(t, err)
	if got := names(ds.Events); !strings.Contains(got, "one") || !strings.Contains(got, "kept-in-window") {
		t.Errorf("restored household has %q", got)
	}
}

// Even if a second window had a deferred repair waiting on Options.Ready, an empty device without known
// erase writes no recovery copy and stops with TroubleGone instead of silently discarding the household.
func TestEmptyDeviceStopsDeferredRepairWithTroubleGone(t *testing.T) {
	d := newDisk()
	fill(t, d)
	d.damaged[saved.DatasetKey] = true
	ready := make(chan struct{})
	two := closedOn(t, keep.NewPlace(d, nil))
	two.Keeper = keep.New(two.place, keep.Options{
		After: two.clock.after,
		Now:   func() time.Time { return two.clock.now },
		Ready: func(ctx context.Context) error {
			select {
			case <-ready:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	})
	ok(t, two.open(t))
	two.change(t, "unsaved-during-deferred-repair")

	// Storage becomes empty while window 2 is waiting on Ready.
	clear(d.values)
	clear(d.damaged)
	close(ready)

	writesBefore := d.writes
	two.clock.ring(t)
	if d.writes != writesBefore || len(d.values) != 0 {
		t.Fatalf("window 2 wrote %d times after storage vanished (deferred repair)", d.writes-writesBefore)
	}
	if got := two.Status(); got.State != settings.SavingStopped || got.Trouble != settings.TroubleGone {
		t.Fatalf("Status = %+v, want SavingStopped/TroubleGone", got)
	}
	if !two.Leave() {
		t.Error("Leave() = false in TroubleGone")
	}
}
