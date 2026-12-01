// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

func TestV2SnapshotBatchRequiresCompletePreparedData(t *testing.T) {
	batch := syncengine.ChangeBatch{Version: 1, ChangeID: "change", WorkspaceID: "workspace", DeviceID: "device", Kind: syncengine.BatchKindSnapshot, SnapshotJSON: []byte(`{"schemaVersion":1}`)}
	raw, err := batch.Encode()
	if err != nil {
		t.Fatal(err)
	}
	wantErr := errors.New("file unavailable")
	if result, err := mapV2SnapshotBatch(raw, func([]byte) ([]byte, error) { return nil, wantErr }); !errors.Is(err, wantErr) || result != nil {
		t.Fatalf("incomplete preparation returned %q, %v", result, err)
	}
	result, err := mapV2SnapshotBatch(raw, func(snapshot []byte) ([]byte, error) {
		if !bytes.Equal(snapshot, batch.SnapshotJSON) {
			t.Fatalf("wrong snapshot: %s", snapshot)
		}
		return []byte(`{"schemaVersion":1,"prepared":true}`), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := syncengine.DecodeChangeBatch(result)
	if err != nil || decoded.ChangeID != batch.ChangeID || !bytes.Contains(decoded.SnapshotJSON, []byte(`"prepared":true`)) {
		t.Fatalf("prepared batch = %s, err = %v", result, err)
	}
	batch.Kind, batch.SnapshotJSON = syncengine.BatchKindRecords, nil
	batch.Changes = []store.RecordChange{{Table: "transactions", ID: "one", After: []byte(`{"id":"one"}`)}}
	raw, err = batch.Encode()
	if err != nil {
		t.Fatal(err)
	}
	result, err = mapV2SnapshotBatch(raw, func([]byte) ([]byte, error) { t.Fatal("transformed a record batch"); return nil, nil })
	if err != nil || !bytes.Equal(result, raw) {
		t.Fatalf("record batch changed: %v", err)
	}
}

func TestV2ConflictArchiveCommitsBothCopiesAtomically(t *testing.T) {
	scope := conflictcheckpoint.Scope{ServerID: "server", AccountID: "account", WorkspaceID: "workspace"}
	a := conflictcheckpoint.Scope{ServerID: "server:account", AccountID: "workspace", WorkspaceID: "other"}
	b := conflictcheckpoint.Scope{ServerID: "server", AccountID: "account:workspace", WorkspaceID: "other"}
	if v2ArchiveScopeKey(v2ArchiveIndexPrefix, a) == v2ArchiveScopeKey(v2ArchiveIndexPrefix, b) {
		t.Fatal("distinct scopes share an archive key")
	}
	indexKey := v2ArchiveScopeKey(v2ArchiveIndexPrefix, scope)
	previous := browserstore.GetString(indexKey)
	defer browserstore.SetMemory(indexKey, previous)
	browserstore.SetMemory(indexKey, "")
	oldCommit := v2ArchiveCommit
	defer func() { v2ArchiveCommit = oldCommit }()
	wantErr := errors.New("quota exceeded")
	v2ArchiveCommit = func(values, expected map[string]string, done func(error)) {
		if len(values) != 2 || expected[indexKey] != "" {
			t.Errorf("unexpected archive transaction: %v", expected)
		}
		var items []v2ArchiveMeta
		if err := json.Unmarshal([]byte(values[indexKey]), &items); err != nil || len(items) != 1 {
			t.Fatalf("bad archive index: %v", err)
		}
		var archived v2ConflictArchive
		dataKey := v2ArchiveScopeKey(v2ArchiveDataPrefix, scope) + ":" + items[0].ID
		if err := json.Unmarshal([]byte(values[dataKey]), &archived); err != nil || !archived.Scope.Same(scope) || !bytes.Contains(archived.Local, []byte("local")) || !bytes.Contains(archived.ServerPreview, []byte("remote")) {
			t.Fatalf("archive did not retain both copies: %v", err)
		}
		done(wantErr)
	}
	err := saveV2ConflictArchive(context.Background(), scope, []byte(`{"local":1}`), []byte(`{"remote":2}`))
	if !errors.Is(err, wantErr) {
		t.Fatalf("failed archive was acknowledged: %v", err)
	}
	if got := browserstore.GetString(indexKey); got != "" {
		t.Fatal("failed archive changed the index")
	}
}

func TestV2UnreadableStateStopsSync(t *testing.T) {
	scope := conflictcheckpoint.Scope{ServerID: "server", AccountID: "account", WorkspaceID: "workspace"}
	state := v2BrowserStateStore{}
	tests := []struct {
		name, key string
		read      func() error
	}{
		{"cursor", v2ScopeKey(v2CursorKeyPrefix, scope), func() error { _, err := state.LoadCursor(scope); return err }},
		{"outbox", v2OutboxStoreKey, func() error { _, err := state.LoadOutbox(); return err }},
		{"conflict", v2ScopeKey(v2ConflictKeyPrefix, scope), func() error { _, err := state.LoadConflict(scope); return err }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			original := browserstore.GetString(tc.key)
			defer browserstore.SetMemory(tc.key, original)
			for _, raw := range []string{"{broken", "null", "{}", "[{}]"} {
				browserstore.SetMemory(tc.key, raw)
				if err := tc.read(); err == nil {
					t.Errorf("accepted invalid state %q", raw)
				}
				if got := browserstore.GetString(tc.key); got != raw {
					t.Error("invalid state was changed")
				}
			}
		})
	}
}

func TestV2StateWritesWaitForDurableReceipt(t *testing.T) {
	oldWrite, oldRemove := v2SecureWrite, v2SecureRemove
	defer func() { v2SecureWrite, v2SecureRemove = oldWrite, oldRemove }()
	wantErr := errors.New("commit failed")
	v2SecureWrite = func(_, _ string, done func(error)) { done(wantErr) }
	v2SecureRemove = func(_ string, done func(error)) { done(wantErr) }
	scope := conflictcheckpoint.Scope{ServerID: "server", AccountID: "account", WorkspaceID: "workspace"}
	state := v2BrowserStateStore{}
	if err := state.SaveCursor(syncengine.WorkspaceCursor{ServerID: scope.ServerID, AccountID: scope.AccountID, WorkspaceID: scope.WorkspaceID}); !errors.Is(err, wantErr) {
		t.Fatalf("cursor write = %v", err)
	}
	if err := state.SaveOutbox([]syncengine.OutboxEntry{{ChangeID: "change"}}); !errors.Is(err, wantErr) {
		t.Fatalf("queue write = %v", err)
	}
	if err := state.SaveOutbox(nil); !errors.Is(err, wantErr) {
		t.Fatalf("queue removal = %v", err)
	}
	if err := state.SaveConflict(syncengine.StoredConflict{Checkpoint: conflictcheckpoint.Checkpoint{ID: "conflict", Scope: scope}}); !errors.Is(err, wantErr) {
		t.Fatalf("conflict write = %v", err)
	}
	if err := state.ClearConflict(scope); !errors.Is(err, wantErr) {
		t.Fatalf("conflict removal = %v", err)
	}
}
