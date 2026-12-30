// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"path/filepath"
	"testing"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
)

// contentsOf counts what the server holds of a workspace, by table.
func contentsOf(t *testing.T, s *Store, userID, workspaceID string) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, table := range []string{"change_log", "change_hash", "ws_snapshot", "keyring"} {
		var n int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE user_id=? AND workspace_id=?`, userID, workspaceID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			out[table] = n
		}
	}
	return out
}

func filledWorkspace(t *testing.T, s *Store, workspaceID string) {
	t.Helper()
	svc, ctx := NewBlobSyncService(s, Config{}), blobSyncContext("u")
	sealed := []byte("sealed")
	if _, err := svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{Workspace: workspaceID, Changes: []backendrpc.BlobChange{{ChangeID: "one", DeviceID: "d", Blob: sealed}}}); err != nil {
		t.Fatal(err)
	}
	if got, err := svc.PutSnapshot(ctx, backendrpc.PutSnapshotRequest{Workspace: workspaceID, CoversSeq: 1, Blob: sealed}); err != nil || !got.Accepted {
		t.Fatalf("snapshot %+v, %v", got, err)
	}
	if got, err := svc.PutKeyring(ctx, backendrpc.PutKeyringRequest{Workspace: workspaceID, Blob: sealed}); err != nil || !got.Updated {
		t.Fatalf("keyring %+v, %v", got, err)
	}
}

func TestADeletedWorkspaceLeavesNoContents(t *testing.T) {
	s, err := OpenStore(filepath.Join(t.TempDir(), "sync.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	filledWorkspace(t, s, "goes")
	filledWorkspace(t, s, "stays")
	before := contentsOf(t, s, "u", "stays")
	if got, err := NewBlobSyncService(s, Config{}).DeleteWorkspace(blobSyncContext("u"), backendrpc.BlobSyncDeleteWorkspaceRequest{Workspace: "goes"}); err != nil || !got.Deleted {
		t.Fatalf("delete %+v, %v", got, err)
	}
	if left := contentsOf(t, s, "u", "goes"); len(left) != 0 {
		t.Errorf("the deleted workspace still has %v", left)
	}
	if left := contentsOf(t, s, "u", "stays"); len(left) != len(before) {
		t.Errorf("the other workspace has %v, had %v", left, before)
	}
}

// One that was deleted when only the note of that was written loses its contents with the update of the server.
func TestAnUpdateDeletesTheContentsOfDeletedWorkspaces(t *testing.T) {
	file := filepath.Join(t.TempDir(), "sync.db")
	s, err := OpenStore(file)
	if err != nil {
		t.Fatal(err)
	}
	filledWorkspace(t, s, "gone")
	filledWorkspace(t, s, "stays")
	for _, stmt := range []string{`UPDATE ws_head SET deleted_at='2026-01-01T00:00:00.000000000Z' WHERE workspace_id='gone'`, `UPDATE schema_meta SET version=25`} {
		if _, err := s.db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if s, err = OpenStore(file); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if left := contentsOf(t, s, "u", "gone"); len(left) != 0 {
		t.Errorf("the deleted workspace still has %v", left)
	}
	if left := contentsOf(t, s, "u", "stays"); len(left) == 0 {
		t.Error("the other workspace lost its contents")
	}
}
