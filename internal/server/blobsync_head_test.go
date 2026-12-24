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
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/syncstate"
)

func int64Ptr(v int64) *int64 { return &v }

func TestBlobSyncAppendChangesExpectedHeadCheck(t *testing.T) {
	s, err := OpenStore(filepath.Join(t.TempDir(), "sync.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	svc := NewBlobSyncService(s, Config{})
	ctx := blobSyncContext("u")

	// Empty workspace has head 0: expecting 1 must report Stale without writing anything.
	resp, err := svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace:    "ws-1",
		ExpectedHead: int64Ptr(1),
		Changes:      []backendrpc.BlobChange{{ChangeID: "c-bad", DeviceID: "d1", Blob: []byte("a")}},
	})
	if err != nil || !resp.Stale || len(resp.Seqs) != 0 {
		t.Fatalf("empty workspace expectedHead=1: resp=%+v err=%v, want Stale=true Seqs=nil", resp, err)
	}
	listed, err := svc.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: "ws-1", Since: 0, Limit: 10})
	if err != nil || listed.Head != 0 || len(listed.Changes) != 0 {
		t.Fatalf("after rejected append on empty workspace: head=%d len=%d err=%v", listed.Head, len(listed.Changes), err)
	}

	// ExpectedHead=0 succeeds on empty workspace -> seq 1.
	resp, err = svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace:    "ws-1",
		ExpectedHead: int64Ptr(0),
		Changes:      []backendrpc.BlobChange{{ChangeID: "c1", DeviceID: "d1", Blob: []byte("first")}},
	})
	if err != nil || resp.Stale || len(resp.Seqs) != 1 || resp.Seqs[0] != 1 {
		t.Fatalf("expectedHead=0 append: resp=%+v err=%v", resp, err)
	}

	// Another device advances head to 2.
	resp, err = svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace:    "ws-1",
		ExpectedHead: int64Ptr(1),
		Changes:      []backendrpc.BlobChange{{ChangeID: "c2-newer", DeviceID: "d2", Blob: []byte("newer")}},
	})
	if err != nil || resp.Stale || len(resp.Seqs) != 1 || resp.Seqs[0] != 2 {
		t.Fatalf("expectedHead=1 append: resp=%+v err=%v", resp, err)
	}

	// Stale device still expecting head=1 is refused (Stale=true) without appending anything.
	resp, err = svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace:    "ws-1",
		ExpectedHead: int64Ptr(1),
		Changes:      []backendrpc.BlobChange{{ChangeID: "c3-stale", DeviceID: "d1", Blob: []byte("stale")}},
	})
	if err != nil || !resp.Stale || len(resp.Seqs) != 0 {
		t.Fatalf("stale expectedHead=1: resp=%+v err=%v, want Stale=true Seqs=nil", resp, err)
	}
	listed, err = svc.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: "ws-1", Since: 0, Limit: 10})
	if err != nil || listed.Head != 2 || len(listed.Changes) != 2 {
		t.Fatalf("after stale reject: head=%d len=%d err=%v, want head=2 len=2", listed.Head, len(listed.Changes), err)
	}

	// Idempotent retry of already-committed c1 succeeds even though head is now 2.
	retry, err := svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace:    "ws-1",
		ExpectedHead: int64Ptr(0),
		Changes:      []backendrpc.BlobChange{{ChangeID: "c1", DeviceID: "d1", Blob: []byte("first")}},
	})
	if err != nil || len(retry.Seqs) != 1 || retry.Seqs[0] != 1 {
		t.Fatalf("idempotent retry after head advance: resp=%+v err=%v", retry, err)
	}

	// Legacy client omitting ExpectedHead still appends cleanly.
	legacy, err := svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace: "ws-1",
		Changes:   []backendrpc.BlobChange{{ChangeID: "c3-legacy", DeviceID: "d3", Blob: []byte("legacy")}},
	})
	if err != nil || len(legacy.Seqs) != 1 || legacy.Seqs[0] != 3 {
		t.Fatalf("legacy append without ExpectedHead: resp=%+v err=%v", legacy, err)
	}
}

type liveBlobSyncTransport struct {
	svc *BlobSyncService
}

func (t *liveBlobSyncTransport) AppendChanges(ctx context.Context, req backendrpc.AppendChangesRequest) (backendrpc.AppendChangesResponse, error) {
	return t.svc.AppendChanges(ctx, req)
}

func (t *liveBlobSyncTransport) ListChanges(ctx context.Context, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
	return t.svc.ListChanges(ctx, req)
}

func (t *liveBlobSyncTransport) PutSnapshot(ctx context.Context, req backendrpc.PutSnapshotRequest) (backendrpc.PutSnapshotResponse, error) {
	return t.svc.PutSnapshot(ctx, req)
}

func (t *liveBlobSyncTransport) GetSnapshot(ctx context.Context, req backendrpc.GetSnapshotRequest) (backendrpc.GetSnapshotResponse, error) {
	return t.svc.GetSnapshot(ctx, req)
}

type noopCipher struct{}

func (noopCipher) Ready() error { return nil }
func (noopCipher) Encrypt(_ context.Context, p []byte) ([]byte, error) {
	return append([]byte(nil), p...), nil
}
func (noopCipher) Decrypt(_ context.Context, c []byte) ([]byte, error) {
	return append([]byte(nil), c...), nil
}

type localSQLiteDataset struct {
	db *store.SQLiteStore
}

func (l *localSQLiteDataset) ExportRedactedJSON() ([]byte, error) {
	ds, err := l.db.Snapshot()
	if err != nil {
		return nil, err
	}
	return store.Export(ds)
}

func (l *localSQLiteDataset) Units() (currency.Units, error) {
	settings, err := l.db.GetSettings()
	return settings.TwoDecimals, err
}

func (l *localSQLiteDataset) ApplyRemoteChanges(changes []store.RecordChange, units currency.Units) error {
	return l.db.ReplayFrom(changes, units)
}

func (l *localSQLiteDataset) ApplyRemoteSnapshot(raw []byte) error {
	ds, err := store.Import(raw)
	if err != nil {
		return err
	}
	return l.db.Load(ds)
}

type memEngineState struct {
	cursors   map[conflictcheckpoint.Scope]syncengine.WorkspaceCursor
	outbox    []syncengine.OutboxEntry
	conflicts map[conflictcheckpoint.Scope]syncengine.StoredConflict
}

func newMemEngineState() *memEngineState {
	return &memEngineState{
		cursors:   map[conflictcheckpoint.Scope]syncengine.WorkspaceCursor{},
		conflicts: map[conflictcheckpoint.Scope]syncengine.StoredConflict{},
	}
}

func (m *memEngineState) LoadCursor(scope conflictcheckpoint.Scope) (syncengine.WorkspaceCursor, error) {
	if c, ok := m.cursors[scope]; ok {
		return c, nil
	}
	return syncengine.WorkspaceCursor{ServerID: scope.ServerID, AccountID: scope.AccountID, WorkspaceID: scope.WorkspaceID}, nil
}

func (m *memEngineState) SaveCursor(c syncengine.WorkspaceCursor) error {
	m.cursors[c.Scope()] = c
	return nil
}

func (m *memEngineState) LoadOutbox() ([]syncengine.OutboxEntry, error) {
	out := make([]syncengine.OutboxEntry, len(m.outbox))
	copy(out, m.outbox)
	return out, nil
}

func (m *memEngineState) SaveOutbox(entries []syncengine.OutboxEntry) error {
	m.outbox = make([]syncengine.OutboxEntry, len(entries))
	copy(m.outbox, entries)
	return nil
}

func (m *memEngineState) LoadConflict(scope conflictcheckpoint.Scope) (*syncengine.StoredConflict, error) {
	c, ok := m.conflicts[scope]
	if !ok {
		return nil, nil
	}
	cp := c
	return &cp, nil
}

func (m *memEngineState) SaveConflict(c syncengine.StoredConflict) error {
	m.conflicts[c.Checkpoint.Scope] = c
	return nil
}

func (m *memEngineState) ClearConflict(scope conflictcheckpoint.Scope) error {
	delete(m.conflicts, scope)
	return nil
}

func copyFileBytes(t *testing.T, src, dst string) {
	t.Helper()
	raw, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read %s: %v", src, err)
	}
	if err := os.WriteFile(dst, raw, 0o600); err != nil {
		t.Fatalf("write %s: %v", dst, err)
	}
}

func recordDelta(t *testing.T, db *store.SQLiteStore, fn func()) []store.RecordChange {
	t.Helper()
	before, err := db.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	fn()
	after, err := db.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	page, err := db.CaptureChanges(before, after, 128)
	if err != nil {
		t.Fatal(err)
	}
	return store.CoalesceChanges(page.Changes)
}

// When the real server SQLite database is restored from an older backup, its
// head drops below the client's AppliedSeq. Syncing after a local edit must
// NOT get stuck in head-mismatch errors or silently overwrite either copy: it
// reads the server's snapshot, takes the conflict path preserving both safety
// copies, and recovers cleanly so subsequent syncs succeed.
func TestBlobSyncServerDatabaseRestoreTriggersConflictAndRecovers(t *testing.T) {
	for _, mode := range []string{"preserve-conflict", "manual-keep-local", "manual-use-server"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			liveDB := filepath.Join(dir, "sync.db")
			backupDB := filepath.Join(dir, "sync.backup.db")

			srvStore, err := OpenStore(liveDB)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if srvStore != nil {
					_ = srvStore.Close()
				}
			})

			transport := &liveBlobSyncTransport{svc: NewBlobSyncService(srvStore, Config{})}
			ctx := blobSyncContext("u")
			scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "u", WorkspaceID: "ws-1"}
			now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

			localDB, err := store.NewMemory()
			if err != nil {
				t.Fatal(err)
			}
			defer localDB.Close()
			if err := localDB.PutAccount(domain.Account{ID: "acc-1", Name: "Checking", Class: domain.ClassAsset, Type: domain.AccountType("checking"), Currency: "USD"}); err != nil {
				t.Fatal(err)
			}
			if err := localDB.PutCategory(domain.Category{ID: "cat-1", Name: "Groceries", Kind: domain.CategoryKind("expense")}); err != nil {
				t.Fatal(err)
			}
			if err := localDB.PutTransaction(domain.Transaction{
				ID: "tx-in-backup", AccountID: "acc-1", CategoryID: "cat-1",
				Date: now, Amount: money.New(-1500, "USD"), Payee: "BackupPayee", Desc: "Present in older server backup",
			}); err != nil {
				t.Fatal(err)
			}

			local := &localSQLiteDataset{db: localDB}
			st := newMemEngineState()

			var preservedServerCopy, preservedLocalCopy []byte
			cfg := syncengine.Config{
				Scope:           scope,
				DeviceID:        "dev-1",
				Now:             func() time.Time { return now },
				HasLocalDataset: func() bool { return true },
			}
			if mode == "preserve-conflict" {
				cfg.PreserveConflict = func(_ context.Context, conflict syncengine.StoredConflict, localJSON []byte) error {
					preservedServerCopy = append([]byte(nil), conflict.ServerJSON...)
					preservedLocalCopy = append([]byte(nil), localJSON...)
					return nil
				}
			}

			eng, err := syncengine.New(cfg, transport, noopCipher{}, local, st)
			if err != nil {
				t.Fatal(err)
			}

			// 1. Initial sync -> server head = 1 with snapshot covering seq 1.
			if err := eng.SyncOnce(ctx); err != nil {
				t.Fatalf("initial SyncOnce: %v", err)
			}
			if eng.Status().AppliedSeq != 1 {
				t.Fatalf("initial AppliedSeq = %d, want 1", eng.Status().AppliedSeq)
			}

			// 2. Back up the real server SQLite database at head = 1.
			if err := srvStore.Close(); err != nil {
				t.Fatal(err)
			}
			srvStore = nil
			copyFileBytes(t, liveDB, backupDB)
			srvStore, err = OpenStore(liveDB)
			if err != nil {
				t.Fatal(err)
			}
			transport.svc = NewBlobSyncService(srvStore, Config{})

			// 3. Sync newer edits after the backup so client advances to head = 2.
			deltaAfterBackup := recordDelta(t, localDB, func() {
				_, _ = localDB.DeleteTransaction("tx-in-backup")
				_ = localDB.PutTransaction(domain.Transaction{
					ID: "tx-after-backup", AccountID: "acc-1", CategoryID: "cat-1",
					Date: now, Amount: money.New(-2200, "USD"), Payee: "AfterBackup", Desc: "Synced after backup",
				})
			})
			if err := eng.EnqueueRecords("chg-after-backup", deltaAfterBackup); err != nil {
				t.Fatal(err)
			}
			if err := eng.SyncOnce(ctx); err != nil {
				t.Fatalf("post-backup SyncOnce: %v", err)
			}
			if eng.Status().AppliedSeq != 2 {
				t.Fatalf("post-backup AppliedSeq = %d, want 2", eng.Status().AppliedSeq)
			}

			// 4. Restore the older server database (head drops from 2 back to 1).
			if err := srvStore.Close(); err != nil {
				t.Fatal(err)
			}
			srvStore = nil
			for _, suffix := range []string{"", "-wal", "-shm"} {
				_ = os.Remove(liveDB + suffix)
			}
			copyFileBytes(t, backupDB, liveDB)
			srvStore, err = OpenStore(liveDB)
			if err != nil {
				t.Fatal(err)
			}
			transport.svc = NewBlobSyncService(srvStore, Config{})

			listed, err := transport.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: scope.WorkspaceID, Since: 0, Limit: 10})
			if err != nil || listed.Head != 1 {
				t.Fatalf("restored server head = %d err=%v, want 1", listed.Head, err)
			}

			// 5. Make a local edit and sync against the rolled-back server.
			deltaLocal := recordDelta(t, localDB, func() {
				_ = localDB.PutTransaction(domain.Transaction{
					ID: "tx-after-restore", AccountID: "acc-1", CategoryID: "cat-1",
					Date: now, Amount: money.New(-3300, "USD"), Payee: "LocalEdit", Desc: "Created after server restore",
				})
			})
			if err := eng.EnqueueRecords("chg-after-restore", deltaLocal); err != nil {
				t.Fatal(err)
			}

			if err := eng.SyncOnce(ctx); err != nil {
				t.Fatalf("SyncOnce after server restore failed (stuck?): %v", err)
			}

			switch mode {
			case "preserve-conflict":
				// Server backup rollback always sets RequiresReview=true (#752), so
				// PreserveConflict must not silently overwrite the restored server
				// before an explicit resolution choice.
				if eng.Status().Phase != syncstate.PhaseConflict {
					t.Fatalf("phase = %s, want %s", eng.Status().Phase, syncstate.PhaseConflict)
				}
				if len(preservedServerCopy) != 0 || len(preservedLocalCopy) != 0 {
					t.Fatal("PreserveConflict silently auto-resolved a server rollback conflict")
				}
				conflict, err := st.LoadConflict(scope)
				if err != nil || conflict == nil || !conflict.RequiresReview {
					t.Fatalf("expected review-required stored conflict, got %v err=%v", conflict, err)
				}
				if !bytes.Contains(conflict.ServerJSON, []byte("tx-in-backup")) {
					t.Fatal("conflict ServerJSON missing tx-in-backup from restored server")
				}
				if !bytes.Contains(conflict.LocalJSON, []byte("tx-after-backup")) || !bytes.Contains(conflict.LocalJSON, []byte("tx-after-restore")) {
					t.Fatal("conflict LocalJSON missing local transactions")
				}
				if afterDetect, _ := transport.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: scope.WorkspaceID, Since: 0, Limit: 10}); afterDetect.Head != 1 {
					t.Fatalf("server head changed before user choice: %d, want 1", afterDetect.Head)
				}
				if err := eng.ResolveKeepLocal(ctx); err != nil {
					t.Fatalf("ResolveKeepLocal after rollback: %v", err)
				}
				if eng.Status().Phase != syncstate.PhaseSynced {
					t.Fatalf("after ResolveKeepLocal phase = %s, want synced", eng.Status().Phase)
				}
				snap, err := transport.GetSnapshot(ctx, backendrpc.GetSnapshotRequest{Workspace: scope.WorkspaceID})
				if err != nil || !snap.Found || !bytes.Contains(snap.Blob, []byte("tx-after-restore")) {
					t.Fatalf("server snapshot after recovery missing local edit: found=%v err=%v", snap.Found, err)
				}
			case "manual-keep-local":
				if eng.Status().Phase != syncstate.PhaseConflict {
					t.Fatalf("phase = %s, want %s", eng.Status().Phase, syncstate.PhaseConflict)
				}
				conflict, err := st.LoadConflict(scope)
				if err != nil || conflict == nil {
					t.Fatalf("expected stored conflict with both copies, got %v err=%v", conflict, err)
				}
				if !bytes.Contains(conflict.ServerJSON, []byte("tx-in-backup")) {
					t.Fatal("conflict ServerJSON missing tx-in-backup")
				}
				if !bytes.Contains(conflict.LocalJSON, []byte("tx-after-backup")) || !bytes.Contains(conflict.LocalJSON, []byte("tx-after-restore")) {
					t.Fatal("conflict LocalJSON missing local transactions")
				}
				// Server was not silently overwritten before the user chose.
				if afterDetect, _ := transport.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: scope.WorkspaceID, Since: 0, Limit: 10}); afterDetect.Head != 1 {
					t.Fatalf("server head changed before user choice: %d, want 1", afterDetect.Head)
				}
				if err := eng.ResolveKeepLocal(ctx); err != nil {
					t.Fatalf("ResolveKeepLocal after rollback: %v", err)
				}
				if eng.Status().Phase != syncstate.PhaseSynced {
					t.Fatalf("after ResolveKeepLocal phase = %s, want synced", eng.Status().Phase)
				}
				snap, err := transport.GetSnapshot(ctx, backendrpc.GetSnapshotRequest{Workspace: scope.WorkspaceID})
				if err != nil || !snap.Found || !bytes.Contains(snap.Blob, []byte("tx-after-restore")) {
					t.Fatalf("server snapshot after ResolveKeepLocal missing local edit: found=%v err=%v", snap.Found, err)
				}
			case "manual-use-server":
				if eng.Status().Phase != syncstate.PhaseConflict {
					t.Fatalf("phase = %s, want %s", eng.Status().Phase, syncstate.PhaseConflict)
				}
				if err := eng.ResolveUseServer(ctx); err != nil {
					t.Fatalf("ResolveUseServer after rollback: %v", err)
				}
				if eng.Status().Phase != syncstate.PhaseSynced || eng.Status().AppliedSeq != 1 {
					t.Fatalf("after ResolveUseServer status = %+v, want synced AppliedSeq=1", eng.Status())
				}
				localAfter, _ := local.ExportRedactedJSON()
				if !bytes.Contains(localAfter, []byte("tx-in-backup")) {
					t.Fatal("after ResolveUseServer local missing tx-in-backup")
				}
			}

			// 6. Verify device is not stuck: a follow-up edit syncs cleanly.
			followUp := recordDelta(t, localDB, func() {
				_ = localDB.PutTransaction(domain.Transaction{
					ID: "tx-followup", AccountID: "acc-1", CategoryID: "cat-1",
					Date: now, Amount: money.New(-4400, "USD"), Payee: "FollowUp", Desc: "After recovery",
				})
			})
			if err := eng.EnqueueRecords("chg-followup", followUp); err != nil {
				t.Fatal(err)
			}
			if err := eng.SyncOnce(ctx); err != nil {
				t.Fatalf("follow-up SyncOnce after recovery failed: %v", err)
			}
			if eng.Status().Phase != syncstate.PhaseSynced {
				t.Fatalf("follow-up phase = %s, want synced", eng.Status().Phase)
			}
			// Verify valid JSON in final server list.
			finalList, err := transport.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: scope.WorkspaceID, Since: 0, Limit: 20})
			if err != nil || len(finalList.Changes) == 0 {
				t.Fatalf("final server list: len=%d err=%v", len(finalList.Changes), err)
			}
			last := finalList.Changes[len(finalList.Changes)-1]
			var probe map[string]any
			if err := json.Unmarshal(last.Blob, &probe); err != nil || !bytes.Contains(last.Blob, []byte("tx-followup")) {
				t.Fatalf("final server change missing tx-followup: err=%v", err)
			}
		})
	}
}
