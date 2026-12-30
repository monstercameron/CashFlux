// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/notifyfeed"
	"github.com/monstercameron/CashFlux/internal/notifyhistory"
	"github.com/monstercameron/CashFlux/internal/store"
)

func mustJSONString(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func mustKVRaw(t *testing.T, s string) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestMergeAlertMapsCombinesListsAndPreservesReadAndDismiss(t *testing.T) {
	before := map[string]string{
		alertFeedKey: mustJSONString(t, []notifyfeed.Item{
			{ID: "bill_due@old@2026-05-01", Title: "Old bill", At: 100},
			{ID: "budget@groceries@2026-05", Title: "Groceries", At: 110},
		}),
		alertDeliveredKey: mustJSONString(t, []string{"bill_due@old@2026-05-01", "budget@groceries@2026-05"}),
		alertArchiveKey: mustJSONString(t, notifyhistory.Archive{Items: []notifyhistory.Record{
			{ID: "bill_due@old@2026-05-01", Message: "Old bill", At: 100},
			{ID: "budget@groceries@2026-05", Message: "Groceries", At: 110},
		}}),
		alertWinsKey: "win-0",
	}

	// Device A dismissed old bill, marked Groceries read, raised A-only alert, and dismissed a shared-offline alert.
	local := map[string]string{
		alertFeedKey: mustJSONString(t, []notifyfeed.Item{
			{ID: "budget@groceries@2026-05", Title: "Groceries", At: 110, Read: true},
			{ID: "note-a", Title: "Only on A", At: 200},
		}),
		alertDeliveredKey: mustJSONString(t, []string{"bill_due@old@2026-05-01", "budget@groceries@2026-05", "bill_due@rent@2026-05-02"}),
		alertArchiveKey: mustJSONString(t, notifyhistory.Archive{Items: []notifyhistory.Record{
			{ID: "bill_due@rent@2026-05-02", Message: "Rent", At: 190},
			{ID: "note-a", Message: "Only on A", At: 200},
			{ID: "budget@groceries@2026-05", Message: "Groceries", At: 110, Read: true},
			{ID: "bill_due@old@2026-05-01", Message: "Old bill", At: 100},
		}}),
		alertWinsKey: "win-0\nwin-a",
	}

	// Device B still has old bill unread, snoozed Groceries, raised rent offline (not dismissed), and raised B-only alert.
	remote := map[string]string{
		alertFeedKey: mustJSONString(t, []notifyfeed.Item{
			{ID: "bill_due@old@2026-05-01", Title: "Old bill", At: 100},
			{ID: "budget@groceries@2026-05", Title: "Groceries", At: 110, SnoozedUntil: 500},
			{ID: "bill_due@rent@2026-05-02", Title: "Rent", At: 195},
			{ID: "note-b", Title: "Only on B", At: 210},
		}),
		alertDeliveredKey: mustJSONString(t, []string{"bill_due@old@2026-05-01", "budget@groceries@2026-05", "bill_due@rent@2026-05-02"}),
		alertArchiveKey: mustJSONString(t, notifyhistory.Archive{Items: []notifyhistory.Record{
			{ID: "note-b", Message: "Only on B", At: 210},
			{ID: "bill_due@rent@2026-05-02", Message: "Rent", At: 195},
			{ID: "budget@groceries@2026-05", Message: "Groceries", At: 110},
			{ID: "bill_due@old@2026-05-01", Message: "Old bill", At: 100},
		}}),
		alertWinsKey: "win-0\nwin-b",
	}

	merged, ok, err := mergeAlertMaps(before, local, remote)
	if err != nil || !ok {
		t.Fatalf("mergeAlertMaps: ok=%v err=%v", ok, err)
	}

	var feed []notifyfeed.Item
	if err := json.Unmarshal([]byte(merged[alertFeedKey]), &feed); err != nil {
		t.Fatalf("decode merged feed: %v", err)
	}
	byID := feedByID(feed)
	if _, exists := byID["bill_due@old@2026-05-01"]; exists {
		t.Errorf("dismissed pre-existing alert came back: %+v", feed)
	}
	if _, exists := byID["bill_due@rent@2026-05-02"]; exists {
		t.Errorf("offline-raised then dismissed alert came back: %+v", feed)
	}
	if _, exists := byID["note-a"]; !exists {
		t.Errorf("A-only alert missing: %+v", feed)
	}
	if _, exists := byID["note-b"]; !exists {
		t.Errorf("B-only alert missing: %+v", feed)
	}
	groc, ok := byID["budget@groceries@2026-05"]
	if !ok || !groc.Read || groc.SnoozedUntil != 500 {
		t.Errorf("groceries alert want Read=true SnoozedUntil=500, got %+v", groc)
	}

	var arch notifyhistory.Archive
	if err := json.Unmarshal([]byte(merged[alertArchiveKey]), &arch); err != nil {
		t.Fatalf("decode merged archive: %v", err)
	}
	archMap := archiveByID(arch.Items)
	if !archMap["budget@groceries@2026-05"].Read {
		t.Errorf("groceries archive record should be marked Read")
	}
	if _, hasA := archMap["note-a"]; !hasA {
		t.Errorf("note-a missing from archive")
	}
	if _, hasB := archMap["note-b"]; !hasB {
		t.Errorf("note-b missing from archive")
	}

	if merged[alertWinsKey] != "win-0\nwin-a\nwin-b" {
		t.Errorf("wins-seen = %q, want win-0\\nwin-a\\nwin-b", merged[alertWinsKey])
	}
}

func TestReconcileBatchesAutoMergesAlertsWithoutConflict(t *testing.T) {
	localPending := []store.RecordChange{
		{
			Table: valueTable, ID: alertFeedKey,
			After: mustKVRaw(t, mustJSONString(t, []notifyfeed.Item{{ID: "note-b", Title: "B", At: 200}})),
		},
	}
	remote := []ChangeBatch{{
		Version: BatchFormatVersion, ChangeID: "c-remote", DeviceID: "dev-a", Kind: BatchKindRecords,
		Changes: []store.RecordChange{
			{
				Table: valueTable, ID: alertFeedKey,
				After: mustKVRaw(t, mustJSONString(t, []notifyfeed.Item{{ID: "note-a", Title: "A", At: 100}})),
			},
		},
	}}

	res := ReconcileBatches(localPending, false, remote)
	if res.HasConflict {
		t.Fatalf("expected alert collision to auto-merge, got conflict on %v", res.CollidingKeys)
	}
	if len(res.ApplyRecords) != 1 || res.ApplyRecords[0].ID != alertFeedKey {
		t.Fatalf("expected 1 merged feed record to apply, got %+v", res.ApplyRecords)
	}
	raw, ok := rawToString(res.ApplyRecords[0].After)
	if !ok {
		t.Fatalf("could not decode merged feed raw")
	}
	var feed []notifyfeed.Item
	if err := json.Unmarshal([]byte(raw), &feed); err != nil {
		t.Fatalf("unmarshal merged feed: %v", err)
	}
	if len(feed) != 2 {
		t.Fatalf("want 2 alerts in merged feed, got %d: %+v", len(feed), feed)
	}
	rk := RecordKey{Table: valueTable, ID: alertFeedKey}
	if res.RewritePending[rk] == nil {
		t.Fatalf("expected RewritePending to carry merged feed back to server")
	}
}

func TestOlderVersionVisitKeysSettleWithoutConflict(t *testing.T) {
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-1"}
	server := newMemBlobSyncServer()
	cipher := &fakeCipher{}
	forOthers := func(changes []store.RecordChange) []store.RecordChange {
		return slices.DeleteFunc(slices.Clone(changes), func(c store.RecordChange) bool {
			return c.Table == valueTable && (c.ID == "cashflux:visit:lastOpen" || c.ID == "cashflux:notify:lastSeen")
		})
	}

	// Simulate an older app version on Device A that did NOT filter cashflux:visit:lastOpen.
	oldA, err := New(Config{Scope: scope, DeviceID: "dev-old"}, server, cipher, newSQLiteLocalAdapter(t), newMemStateStore())
	if err != nil {
		t.Fatal(err)
	}
	if err := oldA.EnqueueRecords("seed", []store.RecordChange{
		{Table: valueTable, ID: "cashflux:theme", After: mustKVRaw(t, "light")},
	}); err != nil {
		t.Fatal(err)
	}
	if err := oldA.SyncOnce(t.Context()); err != nil {
		t.Fatalf("old device seed sync: %v", err)
	}

	// New Device B syncs up to seed, then keeps its own local visit time and a stale queued visit key.
	localB := newSQLiteLocalAdapter(t)
	stateB := newMemStateStore()
	newB, err := New(Config{Scope: scope, DeviceID: "dev-new", ForOthers: forOthers}, server, cipher, localB, stateB)
	if err != nil {
		t.Fatal(err)
	}
	if err := newB.SyncOnce(t.Context()); err != nil {
		t.Fatalf("new device initial sync: %v", err)
	}

	// Older Device A opens Home and pushes cashflux:visit:lastOpen.
	if err := oldA.EnqueueRecords("old-visit", []store.RecordChange{
		{Table: valueTable, ID: "cashflux:visit:lastOpen", After: mustKVRaw(t, "1700000001")},
	}); err != nil {
		t.Fatal(err)
	}
	if err := oldA.SyncOnce(t.Context()); err != nil {
		t.Fatalf("old device visit sync: %v", err)
	}

	ds, err := localB.db.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if ds.KV == nil {
		ds.KV = map[string]string{}
	}
	ds.KV["cashflux:visit:lastOpen"] = "1700000999"
	if err := localB.db.Load(ds); err != nil {
		t.Fatal(err)
	}
	// Also put a stale queued visit key in B's outbox from before upgrade.
	if err := stateB.SaveOutbox([]OutboxEntry{{
		ChangeID: "stale-visit", ServerID: scope.ServerID, AccountID: scope.AccountID, WorkspaceID: scope.WorkspaceID,
		DeviceID: "dev-new", Kind: BatchKindRecords,
		Changes: []store.RecordChange{
			{Table: valueTable, ID: "cashflux:visit:lastOpen", After: mustKVRaw(t, "1700000999")},
		},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := newB.SyncOnce(t.Context()); err != nil {
		t.Fatalf("new device sync: %v", err)
	}
	if st := newB.Status(); st.Phase != "synced" {
		t.Fatalf("want synced phase, got %+v", st)
	}
	afterDS, err := localB.db.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if got := afterDS.KV["cashflux:visit:lastOpen"]; got != "1700000999" {
		t.Fatalf("device B lost its own visit timestamp: got %q, want 1700000999", got)
	}
}

// Alerts that one device changed and put back, in two steps, do not take away what is new on the other one.
func TestAlertsThatWerePutBackKeepWhatTheOtherDeviceHas(t *testing.T) {
	step := func(before, after string) store.RecordChange {
		return store.RecordChange{Table: valueTable, ID: alertWinsKey, Before: mustKVRaw(t, before), After: mustKVRaw(t, after)}
	}
	key := RecordKey{Table: valueTable, ID: alertWinsKey}
	putBack := []store.RecordChange{step("a", "a\nb"), step("a\nb", "a")}
	added := []store.RecordChange{step("a", "a\nc")}

	apply, rewrite, remaining, err := reconcileAutoMergeableChanges(putBack, added, map[RecordKey]struct{}{key: {}})
	if err != nil || len(remaining) > 0 {
		t.Fatalf("put back here: %v, %v", remaining, err)
	}
	if len(apply) != 1 || string(apply[0].After) != string(added[0].After) {
		t.Errorf("put back here: this device gets %+v", apply)
	}
	if again, ok := rewrite[key]; !ok || again != nil {
		t.Errorf("put back here: the steps are still sent, %v %+v", ok, again)
	}

	apply, rewrite, remaining, err = reconcileAutoMergeableChanges(added, putBack, map[RecordKey]struct{}{key: {}})
	if err != nil || len(remaining) > 0 || len(apply) > 0 {
		t.Errorf("put back there: this device gets %+v, %v, %v", apply, remaining, err)
	}
	if again := rewrite[key]; again == nil || string(again.After) != string(added[0].After) {
		t.Errorf("put back there: %+v is sent", again)
	}
}

// Clearing old history belongs to each device. An outbox that an earlier version of the app filled can
// still hold it, and it neither collides with the same clearing elsewhere nor counts as a change.
func TestClearingOldHistoryIsNeverAConflict(t *testing.T) {
	entry := auditlog.Entry{
		ID: "old", At: paperDay, Command: "transactions.edit", Action: "updated",
		Changes: auditlog.Changes{{Table: transactionTable, ID: "x", Fields: []auditlog.FieldValues{{Key: "note", Before: json.RawMessage(`"a"`), After: json.RawMessage(`"b"`)}}}},
	}
	raw := func(e auditlog.Entry) json.RawMessage {
		out, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	cleared := store.RecordChange{Table: auditLogTable, ID: "old", Before: raw(entry), After: raw(entry.WithoutValues())}
	gone := store.RecordChange{Table: auditLogTable, ID: "old", Before: raw(entry)}
	for name, waiting := range map[string]store.RecordChange{"cleared": cleared, "gone": gone} {
		for theirs, remote := range map[string]store.RecordChange{"cleared": cleared, "gone": gone} {
			got := ReconcileBatches([]store.RecordChange{waiting}, false, []ChangeBatch{{Kind: BatchKindRecords, Changes: []store.RecordChange{remote}}})
			if len(got.CollidingKeys) != 0 || got.HasConflict {
				t.Errorf("%s here and %s there: %+v", name, theirs, got)
			}
		}
	}
}
