// SPDX-License-Identifier: MIT

package syncengine

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/store"
)

func value(id, text string) store.RecordChange {
	return store.RecordChange{Table: "settingskv", ID: id, After: json.RawMessage(`"` + text + `"`)}
}

// Whatever is queued, now or by an earlier version, is sent without the values of the device.
func TestWhatBelongsToTheDeviceIsNotSent(t *testing.T) {
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-1"}
	state, server := newMemStateStore(), newMemBlobSyncServer()
	var queued []OutboxEntry
	for _, old := range []OutboxEntry{
		{ChangeID: "old-only", Changes: []store.RecordChange{value("own", "made-up-1")}},
		{ChangeID: "old-both", Changes: []store.RecordChange{value("own", "made-up-1"), value("language", "de")}},
	} {
		old.ServerID, old.AccountID, old.WorkspaceID, old.DeviceID, old.Kind = "srv-1", "acct-1", "ws-1", "dev-a", BatchKindRecords
		queued = append(queued, old)
	}
	if err := state.SaveOutbox(queued); err != nil {
		t.Fatal(err)
	}
	e, err := New(Config{Scope: scope, DeviceID: "dev-a", ForOthers: func(changes []store.RecordChange) []store.RecordChange {
		return slices.DeleteFunc(slices.Clone(changes), func(c store.RecordChange) bool { return c.ID == "own" })
	}}, server, &fakeCipher{}, newSQLiteLocalAdapter(t), state)
	if err != nil {
		t.Fatal(err)
	}
	for id, changes := range map[string][]store.RecordChange{
		"new-only": {value("own", "made-up-2")},
		"new-both": {value("own", "made-up-2"), value("theme", "dark")},
	} {
		if err := e.EnqueueRecords(id, changes); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.SyncOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	var sent []string
	for _, change := range server.changes["ws-1"] {
		plain, err := (&fakeCipher{}).Decrypt(t.Context(), change.Blob)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(plain, []byte("made-up")) {
			t.Errorf("%s has a value of the device: %s", change.ChangeID, plain)
		}
		sent = append(sent, change.ChangeID)
	}
	if !slices.Equal(sent, []string{"old-both", "new-both"}) {
		t.Errorf("sent are %v", sent)
	}
	if outbox, _ := state.LoadOutbox(); len(outbox) != 0 {
		t.Errorf("%d changes still wait", len(outbox))
	}
}

// A whole household is sent when a device syncs for the first time, after a conflict and from time to
// time. It has no values of the device either, also when an earlier version queued it.
func TestAHouseholdIsSentWithoutWhatBelongsToTheDevice(t *testing.T) {
	household := func(own, theme string) []byte {
		t.Helper()
		ds := store.EmptyDataset()
		ds.SettingsKV = map[string]string{"own": own, "theme": theme}
		data, err := store.Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	unreadable := errors.New("cannot be read")
	forOthers := func(data []byte) ([]byte, error) {
		ds, err := store.Import(data)
		if err != nil {
			return nil, err
		}
		if ds.SettingsKV["theme"] == "unreadable" {
			return nil, unreadable
		}
		delete(ds.SettingsKV, "own")
		return store.Export(ds)
	}
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-1"}
	queued := func(theme string) *memStateStore {
		t.Helper()
		state := newMemStateStore()
		if err := state.SaveOutbox([]OutboxEntry{{ChangeID: "old", ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-1",
			DeviceID: "dev-a", Kind: BatchKindSnapshot, SnapshotJSON: household("made-up-1", theme)}}); err != nil {
			t.Fatal(err)
		}
		return state
	}

	for name, state := range map[string]*memStateStore{"first sync": newMemStateStore(), "queued before": queued("dark")} {
		t.Run(name, func(t *testing.T) {
			server, local := newMemBlobSyncServer(), newSQLiteLocalAdapter(t)
			if err := loadJSONIntoStore(local.db, household("made-up-2", "dark")); err != nil {
				t.Fatal(err)
			}
			e, err := New(Config{Scope: scope, DeviceID: "dev-a", SnapshotInterval: 1, HouseholdForOthers: forOthers}, server, &fakeCipher{}, local, state)
			if err != nil {
				t.Fatal(err)
			}
			if err := e.SyncOnce(t.Context()); err != nil {
				t.Fatal(err)
			}
			if len(server.changes["ws-1"]) != 1 || !server.snapshots["ws-1"].Found {
				t.Fatalf("%d changes, snapshot %v", len(server.changes["ws-1"]), server.snapshots["ws-1"].Found)
			}
			for what, blob := range map[string][]byte{"change": server.changes["ws-1"][0].Blob, "snapshot": server.snapshots["ws-1"].Blob} {
				if bytes.Contains(blob, []byte("made-up")) || !bytes.Contains(blob, []byte("dark")) {
					t.Errorf("the %s is %s", what, blob)
				}
			}
			if data, err := local.ExportRedactedJSON(); err != nil || !bytes.Contains(data, []byte("made-up-2")) {
				t.Errorf("the device lost its own value: %s, %v", data, err)
			}
		})
	}

	server := newMemBlobSyncServer()
	e, err := New(Config{Scope: scope, DeviceID: "dev-a", HouseholdForOthers: forOthers}, server, &fakeCipher{}, newSQLiteLocalAdapter(t), queued("unreadable"))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SyncOnce(t.Context()); !errors.Is(err, unreadable) {
		t.Errorf("the error is %v", err)
	}
	if len(server.changes["ws-1"]) != 0 || server.snapshots["ws-1"].Found {
		t.Error("a household that cannot be read was sent")
	}
}
