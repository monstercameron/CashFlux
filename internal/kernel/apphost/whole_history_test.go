// SPDX-License-Identifier: MIT

package apphost

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/store"
)

func exportSizes(t *testing.T, ds store.Dataset) (total, audit int) {
	t.Helper()
	raw, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	auditRaw, err := json.Marshal(ds.AuditEntries)
	if err != nil {
		t.Fatal(err)
	}
	return len(raw), len(auditRaw)
}

func TestStartOwnHistoryStaysSmall(t *testing.T) {
	app, host := emptyHost(t)
	start := time.Now()
	loaded, err := host.Setup.LoadSample(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	loadTime := time.Since(start)
	loadDS, err := app.Store().Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	loadTotal, loadAudit := exportSizes(t, loadDS)
	t.Logf("LoadSample: %d changes, OnlyNow=%v, took=%v, export=%d bytes, auditEntries=%d bytes",
		len(loaded.Changes), loaded.OnlyNow, loadTime, loadTotal, loadAudit)

	before := snapshot(t, app)
	page, err := host.Setup.Page(t.Context(), setup.View{})
	if err != nil {
		t.Fatal(err)
	}
	start = time.Now()
	receipt, err := host.Setup.StartOwn(t.Context(), page.Own.Mark)
	if err != nil {
		t.Fatal(err)
	}
	startOwnTime := time.Since(start)
	ownDS, err := app.Store().Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	ownTotal, ownAudit := exportSizes(t, ownDS)
	t.Logf("StartOwn: %d changes, OnlyNow=%v, took=%v, export=%d bytes, auditEntries=%d bytes",
		len(receipt.Changes), receipt.OnlyNow, startOwnTime, ownTotal, ownAudit)

	if !loaded.OnlyNow {
		t.Errorf("LoadSample receipt.OnlyNow = false, want true")
	}
	if !receipt.OnlyNow {
		t.Errorf("StartOwn receipt.OnlyNow = false, want true")
	}
	if ownTotal >= 10_000 {
		t.Errorf("StartOwn export = %d bytes, want < 10000", ownTotal)
	}
	if ownAudit >= 10_000 {
		t.Errorf("StartOwn auditEntries = %d bytes, want < 10000", ownAudit)
	}
	if loadAudit >= 10_000 {
		t.Errorf("LoadSample auditEntries = %d bytes, want < 10000", loadAudit)
	}

	// Each entry keeps the record count without the records themselves.
	trail := auditlog.NewTrail(ownDS.AuditEntries)
	for name, tc := range map[string]struct {
		id    string
		count int
	}{
		"setup.loadSample": {loaded.EntryID, len(kernel.Describe(loaded.Changes))},
		"setup.startOwn":   {receipt.EntryID, len(kernel.Describe(receipt.Changes))},
	} {
		e, ok := trail.Entry(tc.id)
		if !ok {
			t.Fatalf("%s entry missing", name)
		}
		if !e.Whole || !e.Dropped || e.Size != 0 || len(e.Changes) != 0 || e.Records != tc.count || e.EntityID != "" || e.Summary != "" {
			t.Errorf("%s entry = {Whole:%v Dropped:%v Size:%d len(Changes):%d Records:%d EntityID:%q Summary:%q}, want Whole=true Dropped=true Size=0 len(Changes)=0 Records=%d",
				name, e.Whole, e.Dropped, e.Size, len(e.Changes), e.Records, e.EntityID, e.Summary, tc.count)
		}
	}

	// Check Activity reports StartOwn as Fixed with its record count before Undo.
	checkActivity := func(wantState activity.State) {
		t.Helper()
		act, err := host.Activity.Page(t.Context(), activity.View{})
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, day := range act.Days {
			for _, ch := range day.Changes {
				if ch.ID == receipt.EntryID {
					found = true
					if ch.State != wantState || ch.Records != len(kernel.Describe(receipt.Changes)) || ch.Name != "" {
						t.Errorf("activity StartOwn = %+v, want State=%s Records=%d Name=\"\"", ch, wantState, len(kernel.Describe(receipt.Changes)))
					}
				}
			}
		}
		if !found {
			t.Errorf("StartOwn entry %s not found in activity", receipt.EntryID)
		}
	}
	checkActivity(activity.Fixed)

	// Trimming while the Undo message is still open does not break the Undo.
	if _, err := host.Kernel.TrimHistory(t.Context()); err != nil {
		t.Fatal(err)
	}
	undone, err := host.Kernel.Undo(t.Context(), receipt)
	if err != nil {
		t.Fatal(err)
	}
	if !undone.OnlyNow {
		t.Errorf("Undo(StartOwn) receipt.OnlyNow = false, want true")
	}
	back := snapshot(t, app)
	backDS, err := app.Store().Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	_, undoAudit := exportSizes(t, backDS)
	t.Logf("Undo(StartOwn): %d changes, OnlyNow=%v, auditEntries=%d bytes",
		len(undone.Changes), undone.OnlyNow, undoAudit)
	if undoAudit >= 10_000 {
		t.Errorf("Undo(StartOwn) auditEntries = %d bytes, want < 10000", undoAudit)
	}
	if got, want := len(back.Transactions), len(before.Transactions); got != want {
		t.Errorf("after Undo: %d transactions, want %d", got, want)
	}
	if got, want := len(back.Accounts), len(before.Accounts); got != want {
		t.Errorf("after Undo: %d accounts, want %d", got, want)
	}

	// After Undo, StartOwn is UndoneForGood with the same record count.
	checkActivity(activity.UndoneForGood)
}

func TestTrimHistoryCompactsOldWholeEntries(t *testing.T) {
	app, host := emptyHost(t)
	now := host.Kernel.Now()
	// Build a large old setup.startOwn entry with full deleted sample records.
	changes := make(auditlog.Changes, 0, 2000)
	for range 2000 {
		changes = append(changes, auditlog.RecordChange{
			Table:  "transactions",
			ID:     kernel.NewID(),
			Name:   "Sample coffee shop purchase with a long payee description",
			Before: "check1234567",
			Record: json.RawMessage(`{"id":"tx","payee":"Sample coffee shop","desc":"Sample coffee shop purchase","amount":{"Amount":-450,"Currency":"USD"}}`),
		})
	}
	oldEntry := auditlog.Entry{
		ID:         "old-start-own",
		At:         now.AddDate(0, 0, -2),
		Actor:      "user",
		Action:     "deleted",
		EntityType: "transaction",
		EntityID:   "tx-first",
		Summary:    "Sample coffee shop",
		Command:    "setup.startOwn",
		Needs:      "records",
		Changes:    changes,
	}
	if err := app.Store().PutAuditEntry(oldEntry); err != nil {
		t.Fatal(err)
	}
	dsBefore, err := app.Store().Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	_, auditBefore := exportSizes(t, dsBefore)

	receipt, err := host.Kernel.TrimHistory(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !receipt.Changed() {
		t.Fatal("TrimHistory did not compact the old setup.startOwn entry")
	}
	dsAfter, err := app.Store().Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	_, auditAfter := exportSizes(t, dsAfter)
	t.Logf("old setup.startOwn auditEntries: before=%d bytes, after=%d bytes", auditBefore, auditAfter)

	if auditAfter >= 1_000 {
		t.Errorf("auditAfter = %d bytes, want < 1000", auditAfter)
	}
	got := dsAfter.AuditEntries[0]
	if !got.Whole || !got.Dropped || got.Size != 0 || len(got.Changes) != 0 || got.Records != 2000 || got.EntityType != "" || got.EntityID != "" || got.Summary != "" {
		t.Errorf("compacted entry = %+v", got)
	}
	again, err := host.Kernel.TrimHistory(t.Context())
	if err != nil || again.Changed() {
		t.Errorf("second TrimHistory changed=%v, err=%v", again.Changed(), err)
	}
}
