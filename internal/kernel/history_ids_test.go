// SPDX-License-Identifier: MIT

package kernel_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// TestHistoryIDsNeverRepeatAcrossReloadWindowsAndLegacyEntries checks that the
// kernel history (issue #898) never collides with legacy ae-* entries or
// earlier entries across reloads/restores, two independent kernels, and
// undo/redo cycles.
func TestHistoryIDsNeverRepeatAcrossReloadWindowsAndLegacyEntries(t *testing.T) {
	t.Parallel()

	f1 := kerneltest.New(t)
	baseTime := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f1, kernel.History,
		auditlog.Entry{ID: "ae-1", At: baseTime, Actor: "user", Action: "added", EntityType: "category", EntityID: "old-1", Summary: "Legacy 1"},
		auditlog.Entry{ID: "ae-2", At: baseTime.Add(time.Minute), Actor: "user", Action: "added", EntityType: "category", EntityID: "old-2", Summary: "Legacy 2"},
	)

	seen := map[string]string{
		"ae-1": "Legacy 1",
		"ae-2": "Legacy 2",
	}
	checkNew := func(label, id string) {
		t.Helper()
		if id == "" {
			t.Fatalf("%s returned empty entry ID", label)
		}
		if prev, dup := seen[id]; dup {
			t.Fatalf("%s reused entry ID %q already assigned to %q", label, id, prev)
		}
		seen[id] = label
	}

	r1 := do(t, f1, put("test.add", category("c1", "Food")))
	checkNew("f1.add.c1", r1.EntryID)
	r2 := do(t, f1, put("test.add", category("c2", "Travel")))
	checkNew("f1.add.c2", r2.EntryID)

	// Simulate a reload / restore / second window by copying the persisted records into a fresh kernel.
	f2 := kerneltest.New(t)
	f2.Clock.Set(f1.Now().Add(time.Minute))
	kerneltest.Seed(t, f2, kernel.Categories, kerneltest.All(t, f1, kernel.Categories)...)
	kerneltest.Seed(t, f2, kernel.History, kerneltest.All(t, f1, kernel.History)...)

	r3 := do(t, f1, rename("c1", func(string) string { return "Groceries" }))
	checkNew("f1.rename.c1", r3.EntryID)
	r4 := do(t, f2, rename("c2", func(string) string { return "Trips" }))
	checkNew("f2.rename.c2", r4.EntryID)

	// Verify undo -> redo -> undo on f2 all get distinct IDs.
	u1, err := f2.Reverse(t.Context(), r4.EntryID, yes)
	if err != nil {
		t.Fatalf("first undo: %v", err)
	}
	checkNew("f2.undo1", u1.EntryID)

	redo1, err := f2.Reverse(t.Context(), r4.EntryID, yes)
	if err != nil {
		t.Fatalf("redo: %v", err)
	}
	checkNew("f2.redo1", redo1.EntryID)

	u2, err := f2.Reverse(t.Context(), r4.EntryID, yes)
	if err != nil {
		t.Fatalf("second undo: %v", err)
	}
	checkNew("f2.undo2", u2.EntryID)

	// Legacy entries remain intact and readable in f2.
	byID := map[string]auditlog.Entry{}
	for _, e := range entries(t, f2) {
		byID[e.ID] = e
	}
	for _, want := range []struct {
		id      string
		summary string
	}{
		{"ae-1", "Legacy 1"},
		{"ae-2", "Legacy 2"},
	} {
		got, ok := byID[want.id]
		if !ok || got.Summary != want.summary {
			t.Errorf("legacy entry %s = (%q, %v), want (%q, true)", want.id, got.Summary, ok, want.summary)
		}
	}
}
