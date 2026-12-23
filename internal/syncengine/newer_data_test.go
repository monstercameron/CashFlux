// SPDX-License-Identifier: MIT

package syncengine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

var newerSyncHouseholds = []string{"krw", "kwd", "usd", "krw_legacy"}

func readNewerSyncFixture(t *testing.T, household, file string) []byte {
	t.Helper()
	path := filepath.Join("..", "..", "testdata", "newer", household, file)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", path, err)
	}
	return raw
}

func TestNewerDataSyncV2RecordBatch(t *testing.T) {
	for _, hh := range newerSyncHouseholds {
		t.Run(hh, func(t *testing.T) {
			ctx := context.Background()
			scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-1"}
			srv := newMemBlobSyncServer()
			cipher := &fakeCipher{}
			local := newSQLiteLocalAdapter(t)
			seedHousehold(t, local.db)
			st := newMemStateStore()

			eng, err := New(Config{Scope: scope, DeviceID: "old-main"}, srv, cipher, local, st)
			if err != nil {
				t.Fatal(err)
			}
			// Initial sync succeeds on v2.
			if err := eng.SyncOnce(ctx); err != nil {
				t.Fatalf("initial sync: %v", err)
			}
			beforeJSON, err := local.ExportRedactedJSON()
			if err != nil {
				t.Fatal(err)
			}
			beforeCursor, _ := st.LoadCursor(scope)
			beforeHead := srv.head[scope.WorkspaceID]

			// A newer device pushes a v2 ChangeBatch (records).
			rawBatch := readNewerSyncFixture(t, hh, "batch_v2_records.json")
			encBatch, err := cipher.Encrypt(ctx, rawBatch)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := srv.AppendChanges(ctx, backendrpc.AppendChangesRequest{
				Workspace: scope.WorkspaceID,
				Changes:   []backendrpc.BlobChange{{ChangeID: "new-dev-rec-" + hh, DeviceID: "new-dev", Blob: encBatch}},
			}); err != nil {
				t.Fatal(err)
			}
			serverHeadAfterRemote := srv.head[scope.WorkspaceID]

			syncErr := eng.SyncOnce(ctx)
			afterJSON, _ := local.ExportRedactedJSON()
			afterCursor, _ := st.LoadCursor(scope)
			conflict, _ := st.LoadConflict(scope)
			outbox, _ := st.LoadOutbox()
			status := eng.Status()

			// Can the person still edit locally?
			editErr := local.db.PutTransaction(domain.Transaction{
				ID: "tx-after-refusal", AccountID: "acc-1", CategoryID: "cat-1",
				Date: time.Now().UTC(), Amount: money.New(-250, "USD"), Payee: "Cafe", Desc: "Coffee",
			})

			t.Logf("[SYNC v2 RECORD BATCH | %s] refused=%v err=%q phase=%q msg=%q localUnchanged=%v cursorBefore=%d cursorAfter=%d conflictSaved=%v outboxLen=%d serverHeadBefore=%d serverHeadAfter=%d(remote=%d) localEditOK=%v",
				hh, syncErr != nil, syncErr, status.Phase, status.Message,
				bytes.Equal(beforeJSON, afterJSON), beforeCursor.AppliedSeq, afterCursor.AppliedSeq,
				conflict != nil, len(outbox), beforeHead, srv.head[scope.WorkspaceID], serverHeadAfterRemote, editErr == nil)
		})
	}
}

func TestNewerDataSyncV2SnapshotBatch(t *testing.T) {
	for _, hh := range newerSyncHouseholds {
		t.Run(hh, func(t *testing.T) {
			ctx := context.Background()
			scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-1"}
			srv := newMemBlobSyncServer()
			cipher := &fakeCipher{}
			local := newSQLiteLocalAdapter(t)
			seedHousehold(t, local.db)
			st := newMemStateStore()

			eng, err := New(Config{Scope: scope, DeviceID: "old-main"}, srv, cipher, local, st)
			if err != nil {
				t.Fatal(err)
			}
			if err := eng.SyncOnce(ctx); err != nil {
				t.Fatalf("initial sync: %v", err)
			}
			beforeJSON, _ := local.ExportRedactedJSON()
			beforeCursor, _ := st.LoadCursor(scope)

			// A newer device pushes a v2 ChangeBatch (snapshot of schema 3).
			rawBatch := readNewerSyncFixture(t, hh, "batch_v2_snapshot.json")
			encBatch, err := cipher.Encrypt(ctx, rawBatch)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := srv.AppendChanges(ctx, backendrpc.AppendChangesRequest{
				Workspace: scope.WorkspaceID,
				Changes:   []backendrpc.BlobChange{{ChangeID: "new-dev-snap-" + hh, DeviceID: "new-dev", Blob: encBatch}},
			}); err != nil {
				t.Fatal(err)
			}
			serverHeadAfterRemote := srv.head[scope.WorkspaceID]

			syncErr := eng.SyncOnce(ctx)
			afterJSON, _ := local.ExportRedactedJSON()
			afterCursor, _ := st.LoadCursor(scope)
			conflict, _ := st.LoadConflict(scope)
			outbox, _ := st.LoadOutbox()
			status := eng.Status()

			editErr := local.db.PutTransaction(domain.Transaction{
				ID: "tx-after-refusal", AccountID: "acc-1", CategoryID: "cat-1",
				Date: time.Now().UTC(), Amount: money.New(-250, "USD"), Payee: "Cafe", Desc: "Coffee",
			})

			t.Logf("[SYNC v2 SNAPSHOT BATCH | %s] refused=%v err=%q phase=%q msg=%q localUnchanged=%v cursorBefore=%d cursorAfter=%d conflictSaved=%v outboxLen=%d serverHead=%d(remote=%d) localEditOK=%v",
				hh, syncErr != nil, syncErr, status.Phase, status.Message,
				bytes.Equal(beforeJSON, afterJSON), beforeCursor.AppliedSeq, afterCursor.AppliedSeq,
				conflict != nil, len(outbox), srv.head[scope.WorkspaceID], serverHeadAfterRemote, editErr == nil)
		})
	}
}

func TestNewerDataSyncSchema3ServerSnapshot(t *testing.T) {
	// Test all 3 real client states when GetSnapshot returns a schema-3 snapshot:
	// 1. fresh-empty: brand-new device pulling initial server snapshot (AppliedSeq == 0, local clean)
	// 2. established-no-preserve: device with local unpushed edits (localDirty == true, PreserveConflict == nil)
	// 3. established-with-preserve: production-like device (HasLocalDataset == true, PreserveConflict != nil)
	modes := []string{"fresh-empty", "established-no-preserve", "established-with-preserve"}
	for _, mode := range modes {
		for _, hh := range newerSyncHouseholds {
			t.Run(mode+"/"+hh, func(t *testing.T) {
				ctx := context.Background()
				scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-1"}
				srv := newMemBlobSyncServer()
				cipher := &fakeCipher{}

				// Put a v2 change entry at seq 1 and a schema-3 compacted snapshot covering seq 1.
				rawSnap := readNewerSyncFixture(t, hh, "dataset.json")
				rawBatch := readNewerSyncFixture(t, hh, "batch_v2_snapshot.json")
				encBatch, _ := cipher.Encrypt(ctx, rawBatch)
				encSnap, _ := cipher.Encrypt(ctx, rawSnap)
				_, _ = srv.AppendChanges(ctx, backendrpc.AppendChangesRequest{
					Workspace: scope.WorkspaceID,
					Changes:   []backendrpc.BlobChange{{ChangeID: "seed-v3-" + hh, DeviceID: "new-dev", Blob: encBatch}},
				})
				_, _ = srv.PutSnapshot(ctx, backendrpc.PutSnapshotRequest{
					Workspace: scope.WorkspaceID,
					CoversSeq: 1,
					Blob:      encSnap,
				})

				local := newSQLiteLocalAdapter(t)
				st := newMemStateStore()
				cfg := Config{Scope: scope, DeviceID: "old-main"}

				switch mode {
				case "fresh-empty":
					// Empty store, clean bootstrap.
				case "established-no-preserve":
					seedHousehold(t, local.db)
					_ = engEnqueueLocalEdit(t, scope, st, local.db)
				case "established-with-preserve":
					seedHousehold(t, local.db)
					cfg.HasLocalDataset = func() bool { return true }
					cfg.PreserveConflict = func(context.Context, StoredConflict, []byte) error { return nil }
				}

				beforeJSON, _ := local.ExportRedactedJSON()
				eng, err := New(cfg, srv, cipher, local, st)
				if err != nil {
					t.Fatal(err)
				}

				syncErr := eng.SyncOnce(ctx)
				afterJSON, _ := local.ExportRedactedJSON()
				afterCursor, _ := st.LoadCursor(scope)
				conflict, _ := st.LoadConflict(scope)
				outbox, _ := st.LoadOutbox()
				status := eng.Status()

				var useServerErr, mergeErr, keepLocalErr error
				keepLocalPushed := false
				if conflict != nil {
					useServerErr = eng.ResolveUseServer(ctx)
					if still, _ := st.LoadConflict(scope); still != nil {
						_, mergeErr = eng.ResolveMerge(ctx, PreferServer)
					}
					if still, _ := st.LoadConflict(scope); still != nil {
						headBefore := srv.head[scope.WorkspaceID]
						keepLocalErr = eng.ResolveKeepLocal(ctx)
						keepLocalPushed = srv.head[scope.WorkspaceID] > headBefore
					}
				}
				afterResolveJSON, _ := local.ExportRedactedJSON()

				editErr := local.db.PutTransaction(domain.Transaction{
					ID: "tx-after-snap", AccountID: "acc-1", CategoryID: "cat-1",
					Date: time.Now().UTC(), Amount: money.New(-250, "USD"), Payee: "Cafe", Desc: "Coffee",
				})

				t.Logf("[SYNC SCHEMA-3 SNAPSHOT | %s | %s] syncErr=%q phase=%q msg=%q localUnchanged=%v afterResolveUnchanged=%v cursorAfter=%d conflictSaved=%v outboxLen=%d serverHead=%d useServerErr=%q mergeErr=%q keepLocalErr=%q keepLocalPushed=%v localEditOK=%v",
					mode, hh, syncErr, status.Phase, status.Message,
					bytes.Equal(beforeJSON, afterJSON), bytes.Equal(beforeJSON, afterResolveJSON),
					afterCursor.AppliedSeq, conflict != nil, len(outbox), srv.head[scope.WorkspaceID],
					useServerErr, mergeErr, keepLocalErr, keepLocalPushed, editErr == nil)
			})
		}
	}
}

func engEnqueueLocalEdit(t *testing.T, scope conflictcheckpoint.Scope, st *memStateStore, db *store.SQLiteStore) error {
	t.Helper()
	delta := captureDelta(t, db, func() {
		_ = db.PutTransaction(domain.Transaction{
			ID: "tx-local-only", AccountID: "acc-1", CategoryID: "cat-1",
			Date: time.Now().UTC(), Amount: money.New(-999, "USD"), Payee: "Local Shop", Desc: "Local edit",
		})
	})
	return st.SaveOutbox([]OutboxEntry{{
		ChangeID:    "local-edit-1",
		ServerID:    scope.ServerID,
		AccountID:   scope.AccountID,
		WorkspaceID: scope.WorkspaceID,
		DeviceID:    "old-main",
		Kind:        BatchKindRecords,
		Changes:     delta,
		QueuedAt:    time.Now().UTC(),
	}})
}
