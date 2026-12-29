// SPDX-License-Identifier: MIT

package kernel_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// What a device did whose clock is ahead can be undone here and put back, again and again, and so can what
// was made of it here, right after it was done.
func TestUndoFromTheListAfterAClockThatIsAhead(t *testing.T) {
	name := func(f *kerneltest.Fixture) string {
		if all := kerneltest.All(t, f, kernel.Categories); len(all) == 1 {
			return all[0].Name
		}
		return "gone"
	}
	for title, story := range map[string]func(f, other *kerneltest.Fixture) (entry, undone, back string){
		"added there": func(_, other *kerneltest.Fixture) (string, string, string) {
			return do(t, other, put("test.add", category("a", "A"))).EntryID, "gone", "A"
		},
		"changed there": func(f, other *kerneltest.Fixture) (string, string, string) {
			do(t, f, put("test.add", category("a", "A")))
			return do(t, other, rename("a", func(string) string { return "B" })).EntryID, "A", "B"
		},
		"changed here after it": func(f, other *kerneltest.Fixture) (string, string, string) {
			do(t, other, put("test.add", category("a", "A")))
			return do(t, f, rename("a", func(string) string { return "B" })).EntryID, "A", "B"
		},
		"with what was made of it here": func(f, other *kerneltest.Fixture) (string, string, string) {
			added := do(t, other, put("test.add", category("a", "A")))
			do(t, f, rename("a", func(string) string { return "B" }))
			return added.EntryID, "gone", "B"
		},
	} {
		t.Run(title, func(t *testing.T) {
			f := kerneltest.New(t)
			entry, undone, back := story(f, clockAhead(t, f, 3*time.Hour))
			for _, want := range []string{undone, back, undone, back} {
				if _, err := f.Reverse(t.Context(), entry, yes); err != nil {
					t.Fatalf("getting to %q: %v", want, err)
				}
				if got := name(f); got != want {
					t.Errorf("it is %q, want %q", got, want)
				}
			}
		})
	}
}

// What points to a record came after it, whatever the clocks say, and goes with it.
func TestWhatPointsToARecordCameAfterIt(t *testing.T) {
	f := kerneltest.New(t)
	above := do(t, clockAhead(t, f, 3*time.Hour), put("test.add", category("a", "A")))
	do(t, f, put("test.add", domain.Category{ID: "b", Name: "B", ParentID: "a"}))
	if _, err := f.Reverse(t.Context(), above.EntryID, yes); err != nil || len(kerneltest.All(t, f, kernel.Categories)) != 0 {
		t.Fatalf("undone: %v, %v", err, kerneltest.All(t, f, kernel.Categories))
	}
	if _, err := f.Reverse(t.Context(), above.EntryID, yes); err != nil || len(kerneltest.All(t, f, kernel.Categories)) != 2 {
		t.Fatalf("put back: %v, %v", err, kerneltest.All(t, f, kernel.Categories))
	}
}

// Only what builds on it is later than now, and a time that nobody can count on from is left alone.
func TestAnEntryHasTheTimeOfItsDevice(t *testing.T) {
	f := kerneltest.New(t)
	other := clockAhead(t, f, 3*time.Hour)
	do(t, other, put("test.add", category("a", "A")))
	on := do(t, f, rename("a", func(string) string { return "B" }))
	apart := do(t, f, put("test.add", category("b", "B")))
	other.Clock.Set(time.Date(9999, 12, 31, 23, 59, 59, 999_999_999, time.UTC))
	do(t, other, rename("b", func(string) string { return "C" }))
	last := do(t, f, rename("b", func(string) string { return "D" }))
	for _, e := range entries(t, f) {
		ahead := e.At.Sub(f.Now())
		switch e.ID {
		case on.EntryID:
			if ahead <= 3*time.Hour || ahead > 3*time.Hour+time.Second {
				t.Errorf("the entry on the same record is %v ahead", ahead)
			}
		case apart.EntryID, last.EntryID:
			if ahead > time.Second {
				t.Errorf("the entry of %s is %v ahead", e.Summary, ahead)
			}
		}
	}
}

// An entry that is damaged says nothing about the order. It keeps nobody from working.
func TestADamagedEntryKeepsNobodyFromWorking(t *testing.T) {
	f := kerneltest.New(t)
	do(t, f, put("test.add", category("a", "A")))
	f.Store.Write(t, kernel.History.Table(), "damaged", "no entry")
	do(t, f, rename("a", func(string) string { return "B" }))
	if got := kerneltest.All(t, f, kernel.Categories); len(got) != 1 || got[0].Name != "B" {
		t.Errorf("the household has %v", got)
	}
}
