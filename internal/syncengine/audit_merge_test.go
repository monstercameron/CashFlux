// SPDX-License-Identifier: MIT

package syncengine

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/store"
)

// TestMergeKeepsLegacyAndConcurrentAuditEntries guards issue #898: merging two
// devices' datasets preserves legacy ae-* entries and all entries created
// independently on each device.
func TestMergeKeepsLegacyAndConcurrentAuditEntries(t *testing.T) {
	t.Parallel()

	baseTime := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	legacy1 := auditlog.Entry{ID: "ae-1", At: baseTime, Actor: "user", Action: "added", EntityType: "account", EntityID: "a1", Summary: "Legacy 1"}
	legacy2 := auditlog.Entry{ID: "ae-2", At: baseTime.Add(time.Minute), Actor: "user", Action: "updated", EntityType: "account", EntityID: "a1", Summary: "Legacy 2"}
	fromA := auditlog.Entry{ID: id.New(), At: baseTime.Add(2 * time.Minute), Actor: "user", Action: "added", EntityType: "transaction", EntityID: "t1", Summary: "From device A"}
	fromB := auditlog.Entry{ID: id.New(), At: baseTime.Add(2 * time.Minute), Actor: "user", Action: "added", EntityType: "transaction", EntityID: "t2", Summary: "From device B"}

	base := store.EmptyDataset()
	base.AuditEntries = []auditlog.Entry{legacy1, legacy2}

	deviceA := base
	deviceA.AuditEntries = append(append([]auditlog.Entry(nil), base.AuditEntries...), fromA)
	deviceB := base
	deviceB.AuditEntries = append(append([]auditlog.Entry(nil), base.AuditEntries...), fromB)

	want := map[string]string{
		legacy1.ID: legacy1.Summary,
		legacy2.ID: legacy2.Summary,
		fromA.ID:   fromA.Summary,
		fromB.ID:   fromB.Summary,
	}

	for _, tc := range []struct {
		name        string
		left, right store.Dataset
	}{
		{"A then B", deviceA, deviceB},
		{"B then A", deviceB, deviceA},
	} {
		t.Run(tc.name, func(t *testing.T) {
			merged := mergeTypedDatasetsFull(tc.left, tc.right)
			if len(merged.AuditEntries) != len(want) {
				t.Fatalf("merged AuditEntries len = %d, want %d", len(merged.AuditEntries), len(want))
			}
			got := make(map[string]string, len(merged.AuditEntries))
			for _, e := range merged.AuditEntries {
				got[e.ID] = e.Summary
			}
			for idKey, summary := range want {
				if gotSummary, ok := got[idKey]; !ok || gotSummary != summary {
					t.Errorf("entry %s = (%q, %v), want (%q, true)", idKey, gotSummary, ok, summary)
				}
			}
		})
	}
}
