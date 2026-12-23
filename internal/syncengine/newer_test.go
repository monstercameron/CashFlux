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

// A household on a newer version of the app sends records this version does not know in full. This
// device takes none of them, enters its own PhaseNewerApp state with clear copy, saves no conflict,
// and keeps its own unsent change until it is updated (#774).
func TestAChangeFromANewerAppWaitsForTheUpdate(t *testing.T) {
	// The versions go by the saved household, not by BatchFormatVersion, so that a new version of the
	// household without one for the batches fails here.
	const own, next = store.SchemaVersion - 1, store.SchemaVersion
	ctx := context.Background()
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-default"}
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	for version, taken := range map[int]bool{own: true, next: false} {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			srv, cipher := newMemBlobSyncServer(), &fakeCipher{}
			local, state := newSQLiteLocalAdapter(t), newMemStateStore()
			seedHousehold(t, local.db)
			eng, err := New(Config{Scope: scope, DeviceID: "dev-b", Now: func() time.Time { return now }}, srv, cipher, local, state)
			if err != nil {
				t.Fatal(err)
			}
			if err := eng.SyncOnce(ctx); err != nil {
				t.Fatal(err)
			}
			before := eng.Status().AppliedSeq

			// The other device renames the account and saves something new with it.
			accounts, err := local.db.ListAccounts()
			if err != nil {
				t.Fatal(err)
			}
			renamed := accounts[0]
			renamed.Name = "Everyday"
			raw, err := json.Marshal(renamed)
			if err != nil {
				t.Fatal(err)
			}
			raw = append(raw[:len(raw)-1], `,"fromANewerApp":true}`...)
			batch, err := json.Marshal(ChangeBatch{Version: version, ChangeID: "chg-a", WorkspaceID: scope.WorkspaceID, DeviceID: "dev-a",
				Kind: BatchKindRecords, Changes: []store.RecordChange{{Table: "accounts", ID: renamed.ID, After: raw}}, CreatedAt: now})
			if err != nil {
				t.Fatal(err)
			}
			blob, err := cipher.Encrypt(ctx, batch)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := srv.AppendChanges(ctx, backendrpc.AppendChangesRequest{Workspace: scope.WorkspaceID,
				Changes: []backendrpc.BlobChange{{ChangeID: "chg-a", Blob: blob}}}); err != nil {
				t.Fatal(err)
			}

			change := captureDelta(t, local.db, func() {
				if err := local.db.PutTransaction(domain.Transaction{ID: "tx-b", AccountID: "acc-1", CategoryID: "cat-1",
					Date: now, Amount: money.New(-3200, "USD"), Payee: "Books", Desc: "Books"}); err != nil {
					t.Fatal(err)
				}
			})
			if err := eng.EnqueueRecords("chg-b", change); err != nil {
				t.Fatal(err)
			}

			// Twice: the second try must not step over what the first one refused.
			var syncErr error
			for range 2 {
				syncErr = eng.SyncOnce(ctx)
				if (syncErr == nil) != taken {
					t.Fatalf("taken = %v, and the sync said: %v", taken, syncErr)
				}
			}
			accounts, err = local.db.ListAccounts()
			if err != nil {
				t.Fatal(err)
			}
			waiting, err := state.LoadOutbox()
			if err != nil {
				t.Fatal(err)
			}
			transactions, err := local.db.ListTransactions()
			if err != nil {
				t.Fatal(err)
			}
			if len(transactions) != 2 {
				t.Errorf("this device has %d entries, want its 2", len(transactions))
			}
			sent := len(srv.changes[scope.WorkspaceID])
			if taken {
				if accounts[0].Name != "Everyday" || len(waiting) != 0 || sent != 3 {
					t.Errorf("account %q, %d changes waiting, %d on the server", accounts[0].Name, len(waiting), sent)
				}
				return
			}
			if !errors.Is(syncErr, ErrNewerApp) {
				t.Errorf("err = %v, want ErrNewerApp", syncErr)
			}
			if got := eng.Status(); got.Phase != syncstate.PhaseNewerApp || got.Message != wantNewerAppMessage || !got.NextRetryAt.IsZero() {
				t.Errorf("status = %+v, want phase %q message %q and zero retry", got, syncstate.PhaseNewerApp, wantNewerAppMessage)
			}
			if c, _ := state.LoadConflict(scope); c != nil {
				t.Errorf("unexpected conflict checkpoint saved: %+v", c.Checkpoint.ID)
			}
			if accounts[0].Name != "Checking" {
				t.Errorf("the account became %q", accounts[0].Name)
			}
			if len(waiting) != 1 || waiting[0].ChangeID != "chg-b" || sent != 2 {
				t.Errorf("waiting %+v, %d on the server: the own change has to wait here", waiting, sent)
			}
			if at := eng.Status().AppliedSeq; at != before {
				t.Errorf("read up to %d, was %d: the refused change would never be read again", at, before)
			}
		})
	}
}

// A server snapshot with a newer schemaVersion must be refused before any conflict checkpoint is
// created, including when tailBatches is empty. Nothing is pushed, local data stays intact, and
// sync reports PhaseNewerApp rather than PhaseConflict.
func TestNewerServerSnapshotRefusedWithoutConflict(t *testing.T) {
	ctx := context.Background()
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-default"}
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	modes := []string{"fresh-empty", "established-dirty", "established-with-preserve"}
	for _, mode := range modes {
		for _, withTail := range []bool{false, true} {
			name := fmt.Sprintf("%s/tail=%v", mode, withTail)
			t.Run(name, func(t *testing.T) {
				srv, cipher := newMemBlobSyncServer(), &fakeCipher{}
				seed := newSQLiteLocalAdapter(t)
				seedHousehold(t, seed.db)
				baseJSON, err := seed.ExportRedactedJSON()
				if err != nil {
					t.Fatal(err)
				}
				newerSnap := newerSchemaSnapshotJSON(t, baseJSON)

				snapBatch, err := json.Marshal(ChangeBatch{
					Version:      BatchFormatVersion + 1,
					ChangeID:     "chg-newer-snap",
					WorkspaceID:  scope.WorkspaceID,
					DeviceID:     "new-dev",
					Kind:         BatchKindSnapshot,
					SnapshotJSON: newerSnap,
					CreatedAt:    now,
				})
				if err != nil {
					t.Fatal(err)
				}
				encBatch, _ := cipher.Encrypt(ctx, snapBatch)
				encSnap, _ := cipher.Encrypt(ctx, newerSnap)
				_, _ = srv.AppendChanges(ctx, backendrpc.AppendChangesRequest{
					Workspace: scope.WorkspaceID,
					Changes:   []backendrpc.BlobChange{{ChangeID: "chg-newer-snap", DeviceID: "new-dev", Blob: encBatch}},
				})
				_, _ = srv.PutSnapshot(ctx, backendrpc.PutSnapshotRequest{
					Workspace: scope.WorkspaceID,
					CoversSeq: 1,
					Blob:      encSnap,
				})
				if withTail {
					tailBatch, _ := json.Marshal(ChangeBatch{
						Version:     BatchFormatVersion,
						ChangeID:    "chg-tail",
						WorkspaceID: scope.WorkspaceID,
						DeviceID:    "new-dev",
						Kind:        BatchKindRecords,
						Changes:     []store.RecordChange{{Table: "transactions", ID: "tx-tail", After: []byte(`{"id":"tx-tail"}`)}},
						CreatedAt:   now,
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

				beforeJSON, err := local.ExportRedactedJSON()
				if err != nil {
					t.Fatal(err)
				}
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
				if cur, _ := st.LoadCursor(scope); cur.AppliedSeq != 0 {
					t.Fatalf("cursor advanced to %d, want 0", cur.AppliedSeq)
				}
			})
		}
	}
}

// Even if a conflict checkpoint holding a newer-schema ServerJSON was already saved by an earlier
// build, SyncOnce and all three conflict resolution choices (KeepLocal, UseServer, Merge) must
// refuse with ErrNewerApp / PhaseNewerApp and never push over the server copy or alter local data.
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
			localJSON, err := local.ExportRedactedJSON()
			if err != nil {
				t.Fatal(err)
			}
			newerServerJSON := newerSchemaSnapshotJSON(t, localJSON)

			// Seed server with the newer device's batch so serverHeadBefore == 1.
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

			// Pre-populate a conflict checkpoint as an older build would have saved it.
			if err := st.SaveConflict(StoredConflict{
				Checkpoint: conflictcheckpoint.Checkpoint{
					ID:    "saved-earlier",
					Scope: scope,
					State: conflictcheckpoint.StateKept,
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
				t.Fatalf("%s pushed to server: head went from %d to %d", act.name, serverHeadBefore, srv.head[scope.WorkspaceID])
			}
			afterJSON, _ := local.ExportRedactedJSON()
			if !bytes.Equal(localJSON, afterJSON) {
				t.Fatalf("%s modified local data", act.name)
			}
			if cur, _ := st.LoadCursor(scope); cur.AppliedSeq != 0 {
				t.Fatalf("%s advanced cursor to %d", act.name, cur.AppliedSeq)
			}
		})
	}
}

// A snapshot batch carrying a newer schemaVersion (even in a known batch format version) is also
// refused with ErrNewerApp and PhaseNewerApp rather than a raw error or conflict.
func TestNewerSchemaSnapshotBatchRefusedWithNewerAppState(t *testing.T) {
	ctx := context.Background()
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-default"}
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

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
	beforeJSON, _ := local.ExportRedactedJSON()
	beforeSeq := eng.Status().AppliedSeq

	newerSnap := newerSchemaSnapshotJSON(t, beforeJSON)
	for _, batchVersion := range []int{BatchFormatVersion, BatchFormatVersion + 1} {
		t.Run(fmt.Sprintf("v=%d", batchVersion), func(t *testing.T) {
			raw, _ := json.Marshal(ChangeBatch{
				Version: batchVersion, ChangeID: fmt.Sprintf("chg-snap-%d", batchVersion),
				WorkspaceID: scope.WorkspaceID, DeviceID: "new-dev",
				Kind: BatchKindSnapshot, SnapshotJSON: newerSnap, CreatedAt: now,
			})
			if err := func() error {
				_, decErr := DecodeChangeBatch(raw)
				return decErr
			}(); !errors.Is(err, ErrNewerApp) {
				t.Fatalf("DecodeChangeBatch(v=%d) = %v, want ErrNewerApp", batchVersion, err)
			}
			enc, _ := cipher.Encrypt(ctx, raw)
			_, _ = srv.AppendChanges(ctx, backendrpc.AppendChangesRequest{
				Workspace: scope.WorkspaceID,
				Changes:   []backendrpc.BlobChange{{ChangeID: fmt.Sprintf("chg-snap-%d", batchVersion), DeviceID: "new-dev", Blob: enc}},
			})
			err := eng.SyncOnce(ctx)
			if !errors.Is(err, ErrNewerApp) {
				t.Fatalf("SyncOnce err = %v, want ErrNewerApp", err)
			}
			if got := eng.Status(); got.Phase != syncstate.PhaseNewerApp || got.Message != wantNewerAppMessage {
				t.Fatalf("status = %+v, want phase %q message %q", got, syncstate.PhaseNewerApp, wantNewerAppMessage)
			}
			if c, _ := st.LoadConflict(scope); c != nil {
				t.Fatalf("unexpected conflict saved: %+v", c.Checkpoint.ID)
			}
			afterJSON, _ := local.ExportRedactedJSON()
			if !bytes.Equal(beforeJSON, afterJSON) {
				t.Fatal("local dataset changed")
			}
			if cur, _ := st.LoadCursor(scope); cur.AppliedSeq != beforeSeq {
				t.Fatalf("cursor = %d, want %d", cur.AppliedSeq, beforeSeq)
			}
		})
	}
}
