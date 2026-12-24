// SPDX-License-Identifier: MIT

package appstate_test

import (
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/store"
)

// TestRecordAuditNeverRepeatsOrOverwritesLegacyEntries guards issue #898:
// activity entry IDs must stay unique across reloads, two windows/devices,
// and restores/imports while leaving earlier ae-* entries readable.
func TestRecordAuditNeverRepeatsOrOverwritesLegacyEntries(t *testing.T) {
	t.Parallel()

	baseTime := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	legacy := []auditlog.Entry{
		{ID: "ae-1", At: baseTime, Actor: "user", Action: "added", EntityType: "account", EntityID: "a1", Summary: "Legacy entry 1"},
		{ID: "ae-2", At: baseTime.Add(time.Minute), Actor: "user", Action: "updated", EntityType: "account", EntityID: "a1", Summary: "Legacy entry 2"},
	}

	app1, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatalf("appstate.New (app1): %v", err)
	}
	t.Cleanup(func() { _ = app1.Store().Close() })

	for _, e := range legacy {
		if err := app1.Store().PutAuditEntry(e); err != nil {
			t.Fatalf("PutAuditEntry %s: %v", e.ID, err)
		}
	}

	seen := map[string]string{
		"ae-1": "Legacy entry 1",
		"ae-2": "Legacy entry 2",
	}

	record := func(a *appstate.App, summary string) auditlog.Entry {
		t.Helper()
		e := a.RecordAudit(auditlog.Entry{
			Actor:      "user",
			Action:     "updated",
			EntityType: "account",
			EntityID:   "a1",
			Summary:    summary,
		})
		if e.ID == "" {
			t.Fatalf("RecordAudit(%q) returned empty ID", summary)
		}
		if prev, dup := seen[e.ID]; dup {
			t.Fatalf("RecordAudit(%q) reused ID %q already assigned to %q", summary, e.ID, prev)
		}
		seen[e.ID] = summary
		return e
	}

	record(app1, "Session 1 entry 1")
	record(app1, "Session 1 entry 2")

	// Simulate reload / restore / import through full dataset export and import.
	snap, err := app1.Store().Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	raw, err := store.Export(snap)
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	imported, err := store.Import(raw)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}

	openFromImported := func(name string) *appstate.App {
		t.Helper()
		a, err := appstate.New(io.Discard, false)
		if err != nil {
			t.Fatalf("appstate.New (%s): %v", name, err)
		}
		t.Cleanup(func() { _ = a.Store().Close() })
		if err := a.Store().Load(imported); err != nil {
			t.Fatalf("Load (%s): %v", name, err)
		}
		return a
	}

	// Two fresh instances opened from the same saved state simulate reload and a second window/device.
	app2 := openFromImported("app2")
	app3 := openFromImported("app3")

	record(app2, "Window 1 entry 1")
	record(app2, "Window 1 entry 2")
	record(app3, "Window 2 entry 1")
	record(app3, "Window 2 entry 2")

	// Verify app2 preserved legacy ae-1, ae-2, session 1 entries, and its own entries.
	trail, err := app2.AuditTrail()
	if err != nil {
		t.Fatalf("app2.AuditTrail: %v", err)
	}
	if len(trail) != 6 {
		t.Fatalf("app2 trail len = %d, want 6", len(trail))
	}
	byID := make(map[string]string, len(trail))
	for _, e := range trail {
		byID[e.ID] = e.Summary
	}
	for _, want := range []struct {
		id      string
		summary string
	}{
		{"ae-1", "Legacy entry 1"},
		{"ae-2", "Legacy entry 2"},
	} {
		if got, ok := byID[want.id]; !ok || got != want.summary {
			t.Errorf("legacy entry %s = (%q, %v), want (%q, true)", want.id, got, ok, want.summary)
		}
	}
}
