// SPDX-License-Identifier: MIT

package websync

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

// Both devices renamed the same bill. The list before Combine both and the report after it have to call
// the change that goes by the same name, or the report reads as if something else was lost.
func TestTheReportCallsALossWhatTheListBeforeCalledIt(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	side := func(name string) (store.Dataset, []byte, auditlog.Entry) {
		e := auditlog.Entry{ID: name, At: now, Command: "recurring.edit", Action: "updated", Summary: "Changed a bill", Changes: auditlog.Changes{
			{Table: "recurring", ID: "r0", Name: name, Before: "before", After: name},
		}}
		ds := store.EmptyDataset()
		ds.Recurring = []domain.Recurring{{ID: "r0", Label: name, Amount: money.New(-100, "USD"), Cadence: domain.CadenceMonthly, NextDue: now}}
		ds.AuditEntries = []auditlog.Entry{e}
		raw, err := store.Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		return ds, raw, e
	}
	local, localJSON, mine := side("Rent")
	server, serverJSON, theirs := side("Flat")
	stored := syncengine.StoredConflict{
		LocalJSON: localJSON, ServerJSON: serverJSON,
		CollidingKeys:  []syncengine.RecordKey{{Table: "recurring", ID: "r0"}},
		PendingChanges: []store.RecordChange{{Table: "recurring", ID: "r0", Before: []byte(`{}`), After: []byte(`{}`)}},
	}
	for _, lost := range []auditlog.Entry{mine, theirs} {
		before := describeDroppedEntries([]auditlog.Entry{lost}, server, local)
		after := settledSummaryCombine(syncengine.MergeSummary{Dropped: []auditlog.Entry{lost}}, stored, localJSON, serverJSON).Dropped
		if !slices.Equal(before, after) {
			t.Errorf("before the choice %+v, after it %+v", before, after)
		}
	}
}
