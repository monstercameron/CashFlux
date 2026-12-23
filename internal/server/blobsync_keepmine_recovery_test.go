// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

type directBlobTransport struct {
	svc  *BlobSyncService
	user string
}

func (t directBlobTransport) AppendChanges(ctx context.Context, req backendrpc.AppendChangesRequest) (backendrpc.AppendChangesResponse, error) {
	return t.svc.AppendChanges(ContextWithAuthUser(ctx, AuthUser{ID: t.user}), req)
}
func (t directBlobTransport) ListChanges(ctx context.Context, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
	return t.svc.ListChanges(ContextWithAuthUser(ctx, AuthUser{ID: t.user}), req)
}
func (t directBlobTransport) PutSnapshot(ctx context.Context, req backendrpc.PutSnapshotRequest) (backendrpc.PutSnapshotResponse, error) {
	return t.svc.PutSnapshot(ContextWithAuthUser(ctx, AuthUser{ID: t.user}), req)
}
func (t directBlobTransport) GetSnapshot(ctx context.Context, req backendrpc.GetSnapshotRequest) (backendrpc.GetSnapshotResponse, error) {
	return t.svc.GetSnapshot(ContextWithAuthUser(ctx, AuthUser{ID: t.user}), req)
}

type passthroughCipher struct{}

func (passthroughCipher) Ready() error { return nil }
func (passthroughCipher) Encrypt(_ context.Context, p []byte) ([]byte, error) {
	return append([]byte("enc:"), p...), nil
}
func (passthroughCipher) Decrypt(_ context.Context, c []byte) ([]byte, error) {
	return bytes.TrimPrefix(c, []byte("enc:")), nil
}

type localTestAdapter struct{ db *store.SQLiteStore }

func (a *localTestAdapter) ExportRedactedJSON() ([]byte, error) {
	snap, err := a.db.Snapshot()
	if err != nil {
		return nil, err
	}
	return store.Export(snap)
}
func (a *localTestAdapter) ApplyRemoteChanges(changes []store.RecordChange) error {
	return a.db.ReplayChanges(changes)
}
func (a *localTestAdapter) ApplyRemoteSnapshot(raw []byte) error {
	ds, err := store.Import(raw)
	if err != nil {
		return err
	}
	return a.db.Load(ds)
}

type memSyncState struct {
	cursor   syncengine.WorkspaceCursor
	outbox   []syncengine.OutboxEntry
	conflict *syncengine.StoredConflict
}

func (m *memSyncState) LoadCursor(conflictcheckpoint.Scope) (syncengine.WorkspaceCursor, error) {
	return m.cursor, nil
}
func (m *memSyncState) SaveCursor(c syncengine.WorkspaceCursor) error { m.cursor = c; return nil }
func (m *memSyncState) LoadOutbox() ([]syncengine.OutboxEntry, error) { return m.outbox, nil }
func (m *memSyncState) SaveOutbox(e []syncengine.OutboxEntry) error   { m.outbox = e; return nil }
func (m *memSyncState) LoadConflict(conflictcheckpoint.Scope) (*syncengine.StoredConflict, error) {
	return m.conflict, nil
}
func (m *memSyncState) SaveConflict(c syncengine.StoredConflict) error {
	cp := c
	m.conflict = &cp
	return nil
}
func (m *memSyncState) ClearConflict(conflictcheckpoint.Scope) error { m.conflict = nil; return nil }

// TestKeepMineServerHistory checks what remains in the real server SQLite
// change_log and ws_snapshot tables after today's main app resolves a schema-3
// snapshot conflict with ResolveKeepLocal ("keep mine"), and when recovery
// becomes impossible.
func TestKeepMineServerHistory(t *testing.T) {
	ctx := context.Background()
	s, err := OpenStore(filepath.Join(t.TempDir(), "sync.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	cfg := Config{BlobSyncRetentionDays: 30}
	svc := NewBlobSyncService(s, cfg)
	tr := directBlobTransport{svc: svc, user: "u1"}
	cipher := passthroughCipher{}
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "u1", WorkspaceID: "ws-1"}

	v3Snap, err := os.ReadFile(filepath.Join("..", "..", "testdata", "newer", "krw", "dataset.json"))
	if err != nil {
		t.Fatal(err)
	}
	v2Batch, err := os.ReadFile(filepath.Join("..", "..", "testdata", "newer", "krw", "batch_v2_snapshot.json"))
	if err != nil {
		t.Fatal(err)
	}

	// 1. Newer app writes seq 1 (v2 batch carrying v3 KRW household) + compacted v3 snapshot (covers_seq=1).
	encBatch, _ := cipher.Encrypt(ctx, v2Batch)
	encSnap, _ := cipher.Encrypt(ctx, v3Snap)
	if _, err := tr.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace: scope.WorkspaceID,
		Changes:   []backendrpc.BlobChange{{ChangeID: "new-app-seq1", DeviceID: "new-dev", Blob: encBatch}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.PutSnapshot(ctx, backendrpc.PutSnapshotRequest{
		Workspace: scope.WorkspaceID, CoversSeq: 1, Blob: encSnap,
	}); err != nil {
		t.Fatal(err)
	}

	// 2. Old main app with an established local v2 household syncs -> enters conflict -> user clicks "keep mine".
	db, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Load(store.Dataset{
		Accounts: []domain.Account{{
			ID: "v2-acc", Name: "Old Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OpeningBalance: money.New(50000, "USD"),
		}},
		Settings: store.Settings{BaseCurrency: "USD"},
	}); err != nil {
		t.Fatal(err)
	}
	st := &memSyncState{outbox: []syncengine.OutboxEntry{{
		ChangeID: "old-edit", ServerID: scope.ServerID, AccountID: scope.AccountID,
		WorkspaceID: scope.WorkspaceID, DeviceID: "old-dev", Kind: syncengine.BatchKindRecords,
		Changes: []store.RecordChange{{Table: "accounts", ID: "v2-acc", After: []byte(`{"id":"v2-acc"}`)}},
	}}}
	eng, err := syncengine.New(syncengine.Config{
		Scope: scope, DeviceID: "old-dev", SnapshotInterval: 1,
	}, tr, cipher, &localTestAdapter{db: db}, st)
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.SyncOnce(ctx); err != nil {
		t.Fatalf("unexpected SyncOnce err: %v", err)
	}
	if st.conflict == nil {
		t.Fatal("expected conflict checkpoint on unmodified main")
	}
	if err := eng.ResolveKeepLocal(ctx); err != nil {
		t.Fatalf("ResolveKeepLocal err: %v", err)
	}

	// 3a. Inspect GetSnapshot RPC right after "keep mine".
	latestSnap, err := tr.GetSnapshot(ctx, backendrpc.GetSnapshotRequest{Workspace: scope.WorkspaceID})
	if err != nil {
		t.Fatal(err)
	}
	latestPlain, _ := cipher.Decrypt(ctx, latestSnap.Blob)
	var latestHdr struct {
		SchemaVersion int `json:"schemaVersion"`
	}
	_ = json.Unmarshal(latestPlain, &latestHdr)

	// 3b. Inspect ListChanges(since=0) RPC right after "keep mine" (within 30-day retention).
	listed, err := tr.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: scope.WorkspaceID, Since: 0, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	recoveredFromLog := false
	for _, ch := range listed.Changes {
		if ch.Seq == 1 {
			plain, _ := cipher.Decrypt(ctx, ch.Blob)
			if bytes.Equal(plain, v2Batch) && bytes.Contains(plain, []byte(`"KRW Checking"`)) {
				recoveredFromLog = true
			}
		}
	}

	// 3c. Inspect server SQLite ws_snapshot table directly.
	var snapSeqs []int64
	recoveredFromSnapTable := false
	rows, err := s.db.Query(`SELECT covers_seq, blob FROM ws_snapshot WHERE user_id='u1' AND workspace_id='ws-1' ORDER BY covers_seq DESC`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var seq int64
		var blob []byte
		_ = rows.Scan(&seq, &blob)
		snapSeqs = append(snapSeqs, seq)
		if seq == 1 {
			plain, _ := cipher.Decrypt(ctx, blob)
			if bytes.Equal(plain, v3Snap) {
				recoveredFromSnapTable = true
			}
		}
	}
	rows.Close()

	t.Logf("[KEEP-MINE SERVER HISTORY | immediate] rpcGetSnapshotCovers=%d rpcGetSnapshotSchema=%d rpcListChangesCount=%d(head=%d) recoveredFromChangeLogRPC=%v dbSnapshots=%v recoveredFromSnapshotTable=%v",
		latestSnap.CoversSeq, latestHdr.SchemaVersion, len(listed.Changes), listed.Head, recoveredFromLog, snapSeqs, recoveredFromSnapTable)

	// 3d. After 3 more compacted snapshots (covers_seq=3,4,5) within retention: ws_snapshot keeps LIMIT 3, so covers_seq=1 is pruned!
	now := time.Now().UTC()
	for seq := int64(3); seq <= 5; seq++ {
		_, err := s.appendBlobChanges(ctx, "u1", "ws-1", []storedChange{{ChangeID: "later-" + string(rune('0'+seq)), DeviceID: "old-dev", Blob: encSnap}}, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.putBlobSnapshot(ctx, "u1", "ws-1", seq, encSnap, 30*24*time.Hour, now); err != nil {
			t.Fatal(err)
		}
	}
	var snapSeqsAfter3 []int64
	rows2, _ := s.db.Query(`SELECT covers_seq FROM ws_snapshot WHERE user_id='u1' AND workspace_id='ws-1' ORDER BY covers_seq DESC`)
	for rows2.Next() {
		var seq int64
		_ = rows2.Scan(&seq)
		snapSeqsAfter3 = append(snapSeqsAfter3, seq)
	}
	rows2.Close()
	listedAfter3, _ := tr.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: scope.WorkspaceID, Since: 0, Limit: 50})
	seq1StillInLogWithin30d := len(listedAfter3.Changes) > 0 && listedAfter3.Changes[0].Seq == 1

	// 3e. After a snapshot uploaded 31 days later (past default 30-day retention): change_log prunes seq 1 too!
	later := now.Add(31 * 24 * time.Hour)
	_, err = s.appendBlobChanges(ctx, "u1", "ws-1", []storedChange{{ChangeID: "day31", DeviceID: "old-dev", Blob: encSnap}}, later)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.putBlobSnapshot(ctx, "u1", "ws-1", 6, encSnap, 30*24*time.Hour, later); err != nil {
		t.Fatal(err)
	}
	listedAfter31d, _ := tr.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: scope.WorkspaceID, Since: 0, Limit: 50})
	seq1StillInLogAfter31d := false
	for _, ch := range listedAfter31d.Changes {
		if ch.Seq == 1 {
			seq1StillInLogAfter31d = true
		}
	}

	t.Logf("[KEEP-MINE SERVER HISTORY | after-pruning] dbSnapshotsAfter3More=%v seq1InChangeLogWithin30d=%v seq1InChangeLogAfter31d=%v remainingLogCount=%d",
		snapSeqsAfter3, seq1StillInLogWithin30d, seq1StillInLogAfter31d, len(listedAfter31d.Changes))

	if latestSnap.CoversSeq != 2 || latestHdr.SchemaVersion != 2 {
		t.Fatalf("expected GetSnapshot to return old v2 snapshot at seq 2, got covers=%d schema=%d", latestSnap.CoversSeq, latestHdr.SchemaVersion)
	}
	if !recoveredFromLog || !recoveredFromSnapTable {
		t.Fatalf("expected immediate recovery from both change_log (%v) and ws_snapshot (%v)", recoveredFromLog, recoveredFromSnapTable)
	}
	if !seq1StillInLogWithin30d || seq1StillInLogAfter31d {
		t.Fatalf("unexpected retention pruning: within30d=%v after31d=%v", seq1StillInLogWithin30d, seq1StillInLogAfter31d)
	}
}
