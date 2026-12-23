// SPDX-License-Identifier: MIT

package syncengine

import (
	"bytes"
	"encoding/json"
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
