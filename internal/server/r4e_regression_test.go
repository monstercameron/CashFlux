// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/datasetmerge"
)

func TestTransferWorkspaceMovesSealedSyncRows(t *testing.T) {
	store := openTestStore(t)
	migrateTestUsers(t, store, "user-old", "user-new")
	seedWorkspace(t, store, "user-old", "ws-sealed", "Household", nil)
	seedWorkspace(t, store, "user-new", "ws-target", "Other", []byte(`{"txns":[]}`))
	now := time.Now().UTC()
	stamp := formatTime(now)

	// Populate all sealed sync tables on user-old.
	stmts := []struct {
		query string
		args  []any
	}{
		{`INSERT INTO ws_head(user_id, workspace_id, next_seq, deleted_at, head_hash) VALUES(?, ?, ?, '', ?)`, []any{"user-old", "ws-sealed", 3, "h2"}},
		{`INSERT INTO change_log(user_id, workspace_id, seq, change_id, device_id, size, created_at, blob, chain_hash) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`, []any{"user-old", "ws-sealed", 1, "c1", "d1", 10, stamp, []byte("sealed-ch1"), "h1"}},
		{`INSERT INTO change_hash(user_id, workspace_id, seq, chain_hash) VALUES(?, ?, ?, ?)`, []any{"user-old", "ws-sealed", 1, "h1"}},
		{`INSERT INTO ws_snapshot(user_id, workspace_id, covers_seq, created_at, blob, covers_hash) VALUES(?, ?, ?, ?, ?, ?)`, []any{"user-old", "ws-sealed", 2, stamp, []byte("sealed-snap-bytes"), "h2"}},
		{`INSERT INTO keyring(user_id, workspace_id, version, blob) VALUES(?, ?, ?, ?)`, []any{"user-old", "ws-sealed", 1, []byte("sealed-key")}},
	}
	for _, st := range stmts {
		if _, err := store.db.Exec(st.query, st.args...); err != nil {
			t.Fatalf("seed sealed table: %v", err)
		}
	}

	preview, err := store.PreviewMigration(MigrateTransfer, "user-old", "user-new", "ws-sealed")
	if err != nil {
		t.Fatalf("PreviewMigration: %v", err)
	}
	if preview.Blocked || preview.SourceBytes == 0 {
		t.Fatalf("preview = %+v, want unblocked with sealed bytes", preview)
	}
	if preview.SourceVersion != 2 {
		t.Fatalf("SourceVersion = %d, want 2", preview.SourceVersion)
	}
	for _, w := range preview.Warnings {
		if strings.Contains(w, "empty workspace") {
			t.Fatalf("unexpected empty-workspace warning for sealed household: %q", w)
		}
	}

	// Plaintext replace and merge must refuse sealed workspaces.
	repPrev, err := store.PreviewReplace("user-old", "ws-sealed", "user-new", "ws-target")
	if err != nil || !repPrev.Blocked {
		t.Fatalf("PreviewReplace should block sealed workspace: prev=%+v err=%v", repPrev, err)
	}
	if _, err := store.ReplaceWorkspaceSnapshot("user-old", "ws-sealed", "user-new", "ws-target", now, false); !errors.Is(err, ErrMigrationSealedUnsupported) {
		t.Fatalf("ReplaceWorkspaceSnapshot err = %v, want ErrMigrationSealedUnsupported", err)
	}
	mergePrev, err := store.PreviewMerge("user-old", "ws-sealed", "user-new", "ws-target", datasetmerge.PreferTarget)
	if err != nil || !mergePrev.Blocked {
		t.Fatalf("PreviewMerge should block sealed workspace: prev=%+v err=%v", mergePrev, err)
	}
	if _, _, err := store.MergeWorkspaceSnapshot("user-old", "ws-sealed", "user-new", "ws-target", datasetmerge.PreferTarget, now, false); !errors.Is(err, ErrMigrationSealedUnsupported) {
		t.Fatalf("MergeWorkspaceSnapshot err = %v, want ErrMigrationSealedUnsupported", err)
	}
	if _, err := store.RollbackWorkspaceSnapshot("user-old", "ws-sealed", 1, now); !errors.Is(err, ErrMigrationSealedUnsupported) {
		t.Fatalf("RollbackWorkspaceSnapshot err = %v, want ErrMigrationSealedUnsupported", err)
	}

	suspendAll(t, store, "user-old", "user-new")
	if _, err := store.TransferWorkspace("user-old", "user-new", "ws-sealed", now, true); err != nil {
		t.Fatalf("TransferWorkspace: %v", err)
	}
	for _, table := range sealedWorkspaceTables {
		var oldCount, newCount int
		if err := store.db.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE user_id = ? AND workspace_id = ?`, "user-old", "ws-sealed").Scan(&oldCount); err != nil {
			t.Fatalf("count old %s: %v", table, err)
		}
		if err := store.db.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE user_id = ? AND workspace_id = ?`, "user-new", "ws-sealed").Scan(&newCount); err != nil {
			t.Fatalf("count new %s: %v", table, err)
		}
		if oldCount != 0 || newCount != 1 {
			t.Fatalf("table %s: old=%d new=%d, want old=0 new=1", table, oldCount, newCount)
		}
	}
}

func TestIdempotencyLookupAndSave(t *testing.T) {
	store := openTestStore(t)
	migrateTestUsers(t, store, "u1")
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	if _, _, err := store.GetIdempotencyResult("", "/r", "k"); err == nil {
		t.Fatal("expected error for empty userID")
	}
	if err := store.PutIdempotencyResult(IdempotencyResult{}); err == nil {
		t.Fatal("expected error for incomplete idempotency result")
	}
	if _, found, err := store.GetIdempotencyResult("u1", "/v1/op", "key-1"); err != nil || found {
		t.Fatalf("initial lookup = found:%v err:%v, want false/nil", found, err)
	}

	first := IdempotencyResult{
		UserID: "u1", Route: "/v1/op", Key: "key-1",
		RequestHash: "hash-a", ResponseBody: []byte(`{"ok":true}`), CreatedAt: now,
	}
	if err := store.PutIdempotencyResult(first); err != nil {
		t.Fatalf("PutIdempotencyResult first: %v", err)
	}
	// Repeat save with different body must preserve the original result (DO NOTHING).
	second := first
	second.ResponseBody = []byte(`{"ok":false}`)
	if err := store.PutIdempotencyResult(second); err != nil {
		t.Fatalf("PutIdempotencyResult second: %v", err)
	}
	got, found, err := store.GetIdempotencyResult("u1", "/v1/op", "key-1")
	if err != nil || !found {
		t.Fatalf("lookup after save = found:%v err:%v", found, err)
	}
	if got.RequestHash != "hash-a" || string(got.ResponseBody) != `{"ok":true}` {
		t.Fatalf("got = %+v, want original result preserved", got)
	}
	if !got.CreatedAt.Equal(now) {
		t.Fatalf("CreatedAt = %v, want %v", got.CreatedAt, now)
	}
}
