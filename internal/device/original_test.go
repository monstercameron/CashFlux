// SPDX-License-Identifier: MIT

package device_test

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// whys returns the reasons of the copies, oldest first.
func (f *fixture) whys(t *testing.T) []settings.CopyWhy {
	t.Helper()
	var out []settings.CopyWhy
	for _, each := range must(t, f.Safety).Copies {
		out = append(out, each.Why)
	}
	slices.Reverse(out)
	return out
}

func (f *fixture) hasCopies(t *testing.T, want ...settings.CopyWhy) {
	t.Helper()
	if got := f.whys(t); !slices.Equal(got, want) {
		t.Errorf("copies %q, want %q", got, want)
	}
}

func TestAnOriginalStaysUntilANewerOneHasTheSame(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	first := must(t, with(f.KeepCopy, settings.CopyDebts))
	if first.ID == "" || first.Why != settings.CopyDebts || first.Workspace != "Household" {
		t.Errorf("kept %+v", first)
	}
	again := must(t, with(f.KeepCopy, settings.CopyDebts))
	f.hasCopies(t, settings.CopyDebts)
	if err := failed(f.CopyFile(ctx, first.ID)); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("the replaced copy: %v", err)
	}
	fill(t, f.app, "card")
	must(t, with(f.KeepCopy, settings.CopyDebts))
	f.hasCopies(t, settings.CopyDebts, settings.CopyDebts)
	for range 8 { // more than there is room for
		must(t, f.StartSample)
	}
	if got := f.whys(t); len(got) != 7 || got[0] != settings.CopyDebts || got[1] != settings.CopyDebts {
		t.Errorf("copies %q", got)
	}
	must(t, with(f.GoBack, again.ID))
	if f.accounts() != "checking savings" {
		t.Errorf("went back to %s", f.accounts())
	}
}

func TestTheNewestOriginalOfLateEntriesIsEnough(t *testing.T) {
	f := home(t)
	must(t, with(f.KeepCopy, settings.CopyDebts))
	must(t, with(f.KeepCopy, settings.CopyLateDebts))
	fill(t, f.app, "card")
	must(t, with(f.KeepCopy, settings.CopyLateDebts))
	f.hasCopies(t, settings.CopyDebts, settings.CopyLateDebts)

	ok(t, f.AddBook(t.Context(), "boat", "Boat"))
	if err := failed(f.KeepCopy(t.Context(), settings.CopyLateDebts)); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("an empty workspace: %v", err)
	}
	fill(t, f.app, "boat-loan")
	must(t, with(f.KeepCopy, settings.CopyLateDebts))
	f.hasCopies(t, settings.CopyDebts, settings.CopyLateDebts, settings.CopyLateDebts) // each workspace has its own
}

func TestAnOriginalOfAChangedHouseholdIsNotKept(t *testing.T) {
	f := home(t)
	must(t, with(f.KeepCopy, settings.CopyLateDebts))
	before := maps.Clone(f.drawer.values)
	f.drawer.during = func() { fill(t, f.app, "card") }
	told := len(f.told.receipts)
	if err := failed(f.KeepCopy(t.Context(), settings.CopyLateDebts)); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("changed while it was saved: %v", err)
	}
	if got := maps.Clone(f.drawer.values); !maps.Equal(got, before) || len(f.told.receipts) != told {
		t.Errorf("%d values, want %d as before, and %d receipts", len(got), len(before), len(f.told.receipts)-told)
	}
	must(t, with(f.KeepCopy, settings.CopyLateDebts))
	f.hasCopies(t, settings.CopyLateDebts)
}

func TestAnOriginalThatCannotBeKept(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	if err := failed(f.KeepCopy(ctx, settings.CopySample)); !errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("not a repair: %v", err)
	}
	must(t, with(f.KeepCopy, settings.CopyDebts))
	broken := errors.New("broken")
	f.drawer.unread = broken
	for at := 1; ; at++ {
		f.drawer.failsAt = at
		err := failed(f.KeepCopy(ctx, settings.CopyDebts))
		if f.drawer.failsAt > 0 { // it reads less often than that
			ok(t, err)
			break
		}
		if !errors.Is(err, broken) {
			t.Errorf("read %d: %v", at, err)
		}
	}
	f.drawer.unread, f.drawer.fails = nil, broken
	if err := failed(f.KeepCopy(ctx, settings.CopyDebts)); !errors.Is(err, broken) {
		t.Errorf("not written: %v", err)
	}
	f.drawer.fails = nil
	f.hasCopies(t, settings.CopyDebts)
}

func TestAnOriginalOfAnEarlierVersionSaysWhatItIs(t *testing.T) {
	f := home(t)
	f.drawer.values["cashflux:checkpoints"] = `[
		{"id":"a","at":"2026-12-01T10:00:00Z","label":"x","size":1,"repair":"debts"},
		{"id":"b","at":"2026-12-02T10:00:00Z","label":"x","size":1,"repair":"late-debt-entries"},
		{"id":"c","at":"2026-12-03T10:00:00Z","label":"x","size":1,"repair":"something newer"},
		{"id":"d","at":"2026-12-04T10:00:00Z","label":"x","size":1}]`
	f.hasCopies(t, settings.CopyDebts, settings.CopyLateDebts, settings.CopyBulk, settings.CopyBulk)
}

// Two copies can be from the same moment. The one that was kept later is the newer one then, on the page and
// when there are too many.
func TestCopiesFromTheSameMoment(t *testing.T) {
	f := home(t)
	moment := time.Date(2026, 3, 12, 9, 0, 0, 0, time.UTC)
	f.app.SetClock(func() time.Time { return moment })
	fill(t, f.app, "card")
	must(t, with(f.KeepCopy, settings.CopyDebts))
	must(t, with(f.KeepCopy, settings.CopyLateDebts))
	f.hasCopies(t, settings.CopyDebts, settings.CopyLateDebts)
	must(t, with(f.KeepCopy, settings.CopyDebts)) // it has what the first one has and takes its place
	f.hasCopies(t, settings.CopyLateDebts, settings.CopyDebts)

	// An earlier version wrote this list. It added at the end as well.
	var list []string
	for _, id := range []string{"e", "b", "d", "a", "c"} {
		list = append(list, `{"id":"`+id+`","at":"2026-03-12T09:00:00Z","label":"Import","size":2}`)
		f.drawer.values["cashflux:checkpoint-data:"+id] = "{}"
	}
	f.drawer.values["cashflux:checkpoints"] = "[" + strings.Join(list, ",") + "]"
	ids := func() (out []string) {
		for _, each := range must(t, f.Safety).Copies {
			out = append(out, each.ID)
		}
		return out
	}
	if got := ids(); !slices.Equal(got, []string{"c", "a", "d", "b", "e"}) {
		t.Errorf("the page has %q", got)
	}
	made := must(t, f.StartSample)
	if got := ids(); made == nil || !slices.Equal(got, []string{made.ID, "c", "a", "d", "b"}) {
		t.Errorf("after one more copy than there is room for, the page has %q", got)
	}
	if left, there := f.drawer.values["cashflux:checkpoint-data:e"]; left != "" {
		t.Errorf("what the oldest copy had is still there: %q, %v", left, there)
	}
}
