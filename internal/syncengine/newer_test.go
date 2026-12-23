// SPDX-License-Identifier: MIT

package syncengine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncstate"
)

const wantNewerAppMessage = "Another device uses a newer version of CashFlux. Update this one to sync. Your changes here are kept on this device."

func newerSchemaSnapshotJSON(t *testing.T, base []byte) []byte {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(base, &doc); err != nil {
		t.Fatal(err)
	}
	doc["schemaVersion"] = store.SchemaVersion + 1
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// A batch with a newer format version (e.g. version 2 on a version 1 client) is
// refused with PhaseNewerApp and plain copy, saves no conflict, pushes nothing,
// and keeps local changes intact.
func TestNewerBatchVersionRefusedWithNewerAppState(t *testing.T) {
	ctx := context.Background()
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-default"}
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	for _, kind := range []BatchKind{BatchKindRecords, BatchKindSnapshot} {
		t.Run(string(kind), func(t *testing.T) {
			srv, cipher := newMemBlobSyncServer(), &fakeCipher{}
			local, st := newSQLiteLocalAdapter(t), newMemStateStore()
			seedHousehold(t, local.db)
			eng, err := New(Config{Scope: scope, DeviceID: "old-dev", Now: func() time.Time { return now }}, srv, cipher, local, st)
			if err != nil {
				t.Fatal(err)
			}
			if err := eng.SyncOnce(ctx); err != nil {
				t.Fatal(err)
			}
			beforeSeq := eng.Status().AppliedSeq
			beforeJSON, _ := local.ExportRedactedJSON()

			b := ChangeBatch{
				Version:     BatchFormatVersion + 1,
				ChangeID:    "chg-newer-" + string(kind),
				WorkspaceID: scope.WorkspaceID,
				DeviceID:    "new-dev",
				Kind:        kind,
				CreatedAt:   now,
			}
			if kind == BatchKindRecords {
				b.Changes = []store.RecordChange{{Table: "accounts", ID: "acc-1", After: []byte(`{"id":"acc-1"}`)}}
			} else {
				b.SnapshotJSON = newerSchemaSnapshotJSON(t, beforeJSON)
			}
			raw, _ := json.Marshal(b)
			enc, _ := cipher.Encrypt(ctx, raw)
			_, _ = srv.AppendChanges(ctx, backendrpc.AppendChangesRequest{
				Workspace: scope.WorkspaceID,
				Changes:   []backendrpc.BlobChange{{ChangeID: b.ChangeID, DeviceID: "new-dev", Blob: enc}},
			})
			serverHeadAfterRemote := srv.head[scope.WorkspaceID]

			delta := captureDelta(t, local.db, func() {
				_ = local.db.PutTransaction(domain.Transaction{
					ID: "tx-local", AccountID: "acc-1", CategoryID: "cat-1",
					Date: now, Amount: money.New(-500, "USD"), Payee: "Local", Desc: "Local edit",
				})
			})
			_ = eng.EnqueueRecords("chg-local", delta)
			localWithEdit, _ := local.ExportRedactedJSON()

			err = eng.SyncOnce(ctx)
			if !errors.Is(err, ErrNewerApp) {
				t.Fatalf("SyncOnce err = %v, want ErrNewerApp", err)
			}
			status := eng.Status()
			if status.Phase != syncstate.PhaseNewerApp || status.Message != wantNewerAppMessage || !status.NextRetryAt.IsZero() {
				t.Fatalf("status = %+v, want phase %q message %q zero retry", status, syncstate.PhaseNewerApp, wantNewerAppMessage)
			}
			if c, _ := st.LoadConflict(scope); c != nil {
				t.Fatalf("unexpected conflict checkpoint saved: %+v", c.Checkpoint.ID)
			}
			if srv.head[scope.WorkspaceID] != serverHeadAfterRemote {
				t.Fatalf("pushed to server: head %d != %d", srv.head[scope.WorkspaceID], serverHeadAfterRemote)
			}
			afterJSON, _ := local.ExportRedactedJSON()
			if !bytes.Equal(localWithEdit, afterJSON) {
				t.Fatal("local data was modified")
			}
			if cur, _ := st.LoadCursor(scope); cur.AppliedSeq != beforeSeq {
				t.Fatalf("cursor advanced to %d, want %d", cur.AppliedSeq, beforeSeq)
			}
		})
	}
}

// A server snapshot with a newer schemaVersion must be refused before any conflict
// checkpoint is saved, including when tailBatches is empty.
func TestNewerServerSnapshotRefusedWithoutConflict(t *testing.T) {
	ctx := context.Background()
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-default"}
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	modes := []string{"fresh-empty", "established-dirty", "established-with-preserve"}
	for _, mode := range modes {
		for _, withTail := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/tail=%v", mode, withTail), func(t *testing.T) {
				srv, cipher := newMemBlobSyncServer(), &fakeCipher{}
				seed := newSQLiteLocalAdapter(t)
				seedHousehold(t, seed.db)
				baseJSON, _ := seed.ExportRedactedJSON()
				newerSnap := newerSchemaSnapshotJSON(t, baseJSON)

				snapBatch, _ := json.Marshal(ChangeBatch{
					Version: BatchFormatVersion + 1, ChangeID: "chg-newer-snap",
					WorkspaceID: scope.WorkspaceID, DeviceID: "new-dev",
					Kind: BatchKindSnapshot, SnapshotJSON: newerSnap, CreatedAt: now,
				})
				encBatch, _ := cipher.Encrypt(ctx, snapBatch)
				encSnap, _ := cipher.Encrypt(ctx, newerSnap)
				_, _ = srv.AppendChanges(ctx, backendrpc.AppendChangesRequest{
					Workspace: scope.WorkspaceID,
					Changes:   []backendrpc.BlobChange{{ChangeID: "chg-newer-snap", DeviceID: "new-dev", Blob: encBatch}},
				})
				_, _ = srv.PutSnapshot(ctx, backendrpc.PutSnapshotRequest{
					Workspace: scope.WorkspaceID, CoversSeq: 1, Blob: encSnap,
				})
				if withTail {
					tailBatch, _ := json.Marshal(ChangeBatch{
						Version: BatchFormatVersion, ChangeID: "chg-tail",
						WorkspaceID: scope.WorkspaceID, DeviceID: "new-dev",
						Kind:      BatchKindRecords,
						Changes:   []store.RecordChange{{Table: "transactions", ID: "tx-tail", After: []byte(`{"id":"tx-tail"}`)}},
						CreatedAt: now,
					})
					encTail, _ := cipher.Encrypt(ctx, tailBatch)
					_, _ = srv.AppendChanges(ctx, backendrpc.AppendChangesRequest{
						Workspace: scope.WorkspaceID,
						Changes:   []backendrpc.BlobChange{{ChangeID: "chg-tail", DeviceID: "new-dev", Blob: encTail}},
					})
				}
				serverHeadBefore := srv.head[scope.WorkspaceID]

				local, st := newSQLiteLocalAdapter(t), newMemStateStore()
				cfg := Config{Scope: scope, DeviceID: "old-dev", Now: func() time.Time { return now }}
				switch mode {
				case "fresh-empty":
				case "established-dirty":
					seedHousehold(t, local.db)
					delta := captureDelta(t, local.db, func() {
						_ = local.db.PutTransaction(domain.Transaction{
							ID: "tx-local", AccountID: "acc-1", CategoryID: "cat-1",
							Date: now, Amount: money.New(-500, "USD"), Payee: "Local", Desc: "Local edit",
						})
					})
					_ = st.SaveOutbox([]OutboxEntry{{
						ChangeID: "local-1", ServerID: scope.ServerID, AccountID: scope.AccountID,
						WorkspaceID: scope.WorkspaceID, DeviceID: "old-dev",
						Kind: BatchKindRecords, Changes: delta, QueuedAt: now,
					}})
				case "established-with-preserve":
					seedHousehold(t, local.db)
					cfg.HasLocalDataset = func() bool { return true }
					cfg.PreserveConflict = func(context.Context, StoredConflict, []byte) error {
						t.Error("PreserveConflict must not run for a newer schema snapshot")
						return nil
					}
				}

				beforeJSON, _ := local.ExportRedactedJSON()
				eng, err := New(cfg, srv, cipher, local, st)
				if err != nil {
					t.Fatal(err)
				}

				err = eng.SyncOnce(ctx)
				if !errors.Is(err, ErrNewerApp) {
					t.Fatalf("SyncOnce err = %v, want ErrNewerApp", err)
				}
				status := eng.Status()
				if status.Phase != syncstate.PhaseNewerApp || status.Message != wantNewerAppMessage || status.ConflictID != "" {
					t.Fatalf("status = %+v, want phase %q message %q empty conflictId", status, syncstate.PhaseNewerApp, wantNewerAppMessage)
				}
				if c, _ := st.LoadConflict(scope); c != nil {
					t.Fatalf("conflict checkpoint was saved for newer schema snapshot: %+v", c.Checkpoint.ID)
				}
				if srv.head[scope.WorkspaceID] != serverHeadBefore {
					t.Fatalf("server head changed from %d to %d", serverHeadBefore, srv.head[scope.WorkspaceID])
				}
				afterJSON, _ := local.ExportRedactedJSON()
				if !bytes.Equal(beforeJSON, afterJSON) {
					t.Fatal("local dataset was modified")
				}
			})
		}
	}
}

// Even if a conflict checkpoint holding a newer-schema ServerJSON was saved earlier,
// ResolveKeepLocal, ResolveUseServer, ResolveMerge, and SyncOnce must all refuse with
// ErrNewerApp and PhaseNewerApp without pushing or changing local data.
func TestStoredConflictWithNewerServerSnapshotRefusesAllChoices(t *testing.T) {
	ctx := context.Background()
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-default"}
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	actions := []struct {
		name             string
		preserveConflict bool
		run              func(eng *Engine) error
	}{
		{name: "keep-local", run: func(eng *Engine) error { return eng.ResolveKeepLocal(ctx) }},
		{name: "use-server", run: func(eng *Engine) error { return eng.ResolveUseServer(ctx) }},
		{name: "merge-prefer-local", run: func(eng *Engine) error { _, err := eng.ResolveMerge(ctx, PreferLocal); return err }},
		{name: "merge-prefer-server", run: func(eng *Engine) error { _, err := eng.ResolveMerge(ctx, PreferServer); return err }},
		{name: "sync-once", run: func(eng *Engine) error { return eng.SyncOnce(ctx) }},
		{name: "sync-once-with-preserve", preserveConflict: true, run: func(eng *Engine) error { return eng.SyncOnce(ctx) }},
	}

	for _, act := range actions {
		t.Run(act.name, func(t *testing.T) {
			srv, cipher := newMemBlobSyncServer(), &fakeCipher{}
			local, st := newSQLiteLocalAdapter(t), newMemStateStore()
			seedHousehold(t, local.db)
			localJSON, _ := local.ExportRedactedJSON()
			newerServerJSON := newerSchemaSnapshotJSON(t, localJSON)

			snapBatch, _ := json.Marshal(ChangeBatch{
				Version: BatchFormatVersion + 1, ChangeID: "chg-new", WorkspaceID: scope.WorkspaceID,
				DeviceID: "new-dev", Kind: BatchKindSnapshot, SnapshotJSON: newerServerJSON, CreatedAt: now,
			})
			encBatch, _ := cipher.Encrypt(ctx, snapBatch)
			_, _ = srv.AppendChanges(ctx, backendrpc.AppendChangesRequest{
				Workspace: scope.WorkspaceID,
				Changes:   []backendrpc.BlobChange{{ChangeID: "chg-new", DeviceID: "new-dev", Blob: encBatch}},
			})
			serverHeadBefore := srv.head[scope.WorkspaceID]

			if err := st.SaveConflict(StoredConflict{
				Checkpoint: conflictcheckpoint.Checkpoint{
					ID: "saved-earlier", Scope: scope, State: conflictcheckpoint.StateKept,
				},
				LocalJSON:     localJSON,
				ServerJSON:    newerServerJSON,
				ServerHeadSeq: serverHeadBefore,
			}); err != nil {
				t.Fatal(err)
			}

			cfg := Config{Scope: scope, DeviceID: "old-dev", Now: func() time.Time { return now }}
			if act.preserveConflict {
				cfg.PreserveConflict = func(context.Context, StoredConflict, []byte) error {
					t.Error("PreserveConflict must not run on a newer-schema stored conflict")
					return nil
				}
			}
			eng, err := New(cfg, srv, cipher, local, st)
			if err != nil {
				t.Fatal(err)
			}

			err = act.run(eng)
			if !errors.Is(err, ErrNewerApp) {
				t.Fatalf("%s err = %v, want ErrNewerApp", act.name, err)
			}
			status := eng.Status()
			if status.Phase != syncstate.PhaseNewerApp || status.Message != wantNewerAppMessage || status.ConflictID != "" {
				t.Fatalf("%s status = %+v, want phase %q message %q empty conflictId", act.name, status, syncstate.PhaseNewerApp, wantNewerAppMessage)
			}
			if srv.head[scope.WorkspaceID] != serverHeadBefore {
				t.Fatalf("%s pushed to server: head %d -> %d", act.name, serverHeadBefore, srv.head[scope.WorkspaceID])
			}
			afterJSON, _ := local.ExportRedactedJSON()
			if !bytes.Equal(localJSON, afterJSON) {
				t.Fatalf("%s modified local data", act.name)
			}
		})
	}
}
