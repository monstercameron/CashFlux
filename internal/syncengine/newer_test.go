// SPDX-License-Identifier: MIT

package syncengine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncstate"
)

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
// refused with PhaseNewerApp, saves no conflict, pushes nothing, and keeps
// local changes intact.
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
			if status.Phase != syncstate.PhaseNewerApp || status.Message != "" || !status.NextRetryAt.IsZero() {
				t.Fatalf("status = %+v, want phase %q empty message zero retry", status, syncstate.PhaseNewerApp)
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
				if status.Phase != syncstate.PhaseNewerApp || status.Message != "" || status.ConflictID != "" {
					t.Fatalf("status = %+v, want phase %q empty message empty conflictId", status, syncstate.PhaseNewerApp)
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
			if status.Phase != syncstate.PhaseNewerApp || status.Message != "" || status.ConflictID != "" {
				t.Fatalf("%s status = %+v, want phase %q empty message empty conflictId", act.name, status, syncstate.PhaseNewerApp)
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

type spyTransport struct {
	Transport
	mu            sync.Mutex
	appendCalls   int
	putSnapCalls  int
	beforeAppend  func()
	lastAppendReq backendrpc.AppendChangesRequest
}

func (s *spyTransport) AppendChanges(ctx context.Context, req backendrpc.AppendChangesRequest) (backendrpc.AppendChangesResponse, error) {
	s.mu.Lock()
	s.appendCalls++
	s.lastAppendReq = req
	hook := s.beforeAppend
	s.beforeAppend = nil
	s.mu.Unlock()
	if hook != nil {
		hook()
	}
	return s.Transport.AppendChanges(ctx, req)
}

func (s *spyTransport) PutSnapshot(ctx context.Context, req backendrpc.PutSnapshotRequest) (backendrpc.PutSnapshotResponse, error) {
	s.mu.Lock()
	s.putSnapCalls++
	s.mu.Unlock()
	return s.Transport.PutSnapshot(ctx, req)
}

// Within a single sync cycle, pull always runs before push (zero appends when a
// newer batch is already on the server), and when a newer batch arrives on the
// server BETWEEN pull and push, the server's expectedHead check refuses the
// append so nothing is written and the next cycle ends in PhaseNewerApp rather
// than PhaseConflict.
func TestOrderWithinCyclePullBeforePushAndRaceRefusedByServerHead(t *testing.T) {
	ctx := context.Background()
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-default"}
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	t.Run("pull-before-push-never-calls-append", func(t *testing.T) {
		srv, cipher := newMemBlobSyncServer(), &fakeCipher{}
		spy := &spyTransport{Transport: srv}
		local, st := newSQLiteLocalAdapter(t), newMemStateStore()
		seedHousehold(t, local.db)
		eng, err := New(Config{Scope: scope, DeviceID: "old-dev", Now: func() time.Time { return now }}, spy, cipher, local, st)
		if err != nil {
			t.Fatal(err)
		}
		if err := eng.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		appendsBefore := spy.appendCalls
		snapsBefore := spy.putSnapCalls

		// Remote newer batch arrives before this device's cycle starts.
		newerRaw, _ := json.Marshal(ChangeBatch{
			Version: BatchFormatVersion + 1, ChangeID: "chg-newer-pre",
			WorkspaceID: scope.WorkspaceID, DeviceID: "new-dev",
			Kind:      BatchKindRecords,
			Changes:   []store.RecordChange{{Table: "accounts", ID: "acc-1", After: []byte(`{"id":"acc-1"}`)}},
			CreatedAt: now,
		})
		encNewer, _ := cipher.Encrypt(ctx, newerRaw)
		_, _ = srv.AppendChanges(ctx, backendrpc.AppendChangesRequest{
			Workspace: scope.WorkspaceID,
			Changes:   []backendrpc.BlobChange{{ChangeID: "chg-newer-pre", DeviceID: "new-dev", Blob: encNewer}},
		})

		delta := captureDelta(t, local.db, func() {
			_ = local.db.PutTransaction(domain.Transaction{
				ID: "tx-local-pre", AccountID: "acc-1", CategoryID: "cat-1",
				Date: now, Amount: money.New(-400, "USD"), Payee: "Local", Desc: "Unsent",
			})
		})
		_ = eng.EnqueueRecords("chg-local-pre", delta)

		err = eng.SyncOnce(ctx)
		if !errors.Is(err, ErrNewerApp) {
			t.Fatalf("SyncOnce err = %v, want ErrNewerApp", err)
		}
		if spy.appendCalls != appendsBefore || spy.putSnapCalls != snapsBefore {
			t.Fatalf("writes occurred before pull saw newer batch: appends %d->%d snaps %d->%d",
				appendsBefore, spy.appendCalls, snapsBefore, spy.putSnapCalls)
		}
		if eng.Status().Phase != syncstate.PhaseNewerApp {
			t.Fatalf("phase = %s, want %s", eng.Status().Phase, syncstate.PhaseNewerApp)
		}
	})

	for _, raceKind := range []string{"newer-batch-v2", "newer-snapshot-schema"} {
		t.Run("race-between-pull-and-push/"+raceKind, func(t *testing.T) {
			srv, cipher := newMemBlobSyncServer(), &fakeCipher{}
			spy := &spyTransport{Transport: srv}
			local, st := newSQLiteLocalAdapter(t), newMemStateStore()
			seedHousehold(t, local.db)
			var phases []syncstate.SyncPhase
			eng, err := New(Config{
				Scope:            scope,
				DeviceID:         "old-dev",
				SnapshotInterval: 1, // ensure compaction would fire if push weren't refused
				Now:              func() time.Time { return now },
				OnStatus:         func(s StatusSnapshot) { phases = append(phases, s.Phase) },
			}, spy, cipher, local, st)
			if err != nil {
				t.Fatal(err)
			}
			if err := eng.SyncOnce(ctx); err != nil {
				t.Fatal(err)
			}
			phases = nil
			baseSeq := eng.Status().AppliedSeq
			baseJSON, _ := local.ExportRedactedJSON()
			snapsBefore := spy.putSnapCalls

			delta := captureDelta(t, local.db, func() {
				_ = local.db.PutTransaction(domain.Transaction{
					ID: "tx-race", AccountID: "acc-1", CategoryID: "cat-1",
					Date: now, Amount: money.New(-900, "USD"), Payee: "Race", Desc: "Queued",
				})
			})
			_ = eng.EnqueueRecords("chg-local-race", delta)
			localWithEdit, _ := local.ExportRedactedJSON()

			// Inject a newer remote batch on the server strictly AFTER ListChanges
			// returns clean and strictly BEFORE AppendChanges reaches the server.
			spy.beforeAppend = func() {
				b := ChangeBatch{
					Version:     BatchFormatVersion + 1,
					ChangeID:    "chg-intervening-" + raceKind,
					WorkspaceID: scope.WorkspaceID,
					DeviceID:    "new-dev",
					CreatedAt:   now,
				}
				if raceKind == "newer-batch-v2" {
					b.Kind = BatchKindRecords
					b.Changes = []store.RecordChange{{Table: "accounts", ID: "acc-1", After: []byte(`{"id":"acc-1"}`)}}
				} else {
					b.Version = BatchFormatVersion
					b.Kind = BatchKindSnapshot
					b.SnapshotJSON = newerSchemaSnapshotJSON(t, baseJSON)
				}
				raw, _ := json.Marshal(b)
				enc, _ := cipher.Encrypt(ctx, raw)
				_, _ = srv.AppendChanges(ctx, backendrpc.AppendChangesRequest{
					Workspace: scope.WorkspaceID,
					Changes:   []backendrpc.BlobChange{{ChangeID: b.ChangeID, DeviceID: "new-dev", Blob: enc}},
				})
			}

			// Pull sees baseSeq, AppendChanges sends ExpectedHead=baseSeq and is
			// refused by the server's head check, then the same cycle immediately
			// pulls the intervening newer batch and ends in PhaseNewerApp — never
			// PhaseError or PhaseConflict — with nothing written and local intact.
			err = eng.SyncOnce(ctx)
			if !errors.Is(err, ErrNewerApp) {
				t.Fatalf("SyncOnce err = %v, want ErrNewerApp", err)
			}
			if spy.lastAppendReq.ExpectedHead == nil || *spy.lastAppendReq.ExpectedHead != baseSeq {
				t.Fatalf("AppendChanges ExpectedHead = %v, want %d", spy.lastAppendReq.ExpectedHead, baseSeq)
			}
			if srv.head[scope.WorkspaceID] != baseSeq+1 {
				t.Fatalf("server head = %d, want %d (stale append must not have landed)", srv.head[scope.WorkspaceID], baseSeq+1)
			}
			if spy.putSnapCalls != snapsBefore {
				t.Fatalf("PutSnapshot ran after head mismatch: %d -> %d", snapsBefore, spy.putSnapCalls)
			}
			if outbox, _ := st.LoadOutbox(); len(OutboxForScope(outbox, scope)) != 1 {
				t.Fatalf("outbox lost waiting change after race: %+v", outbox)
			}
			for _, ph := range phases {
				if ph == syncstate.PhaseError || ph == syncstate.PhaseConflict {
					t.Fatalf("unexpected phase %s during race (all phases=%v)", ph, phases)
				}
			}
			if eng.Status().Phase != syncstate.PhaseNewerApp {
				t.Fatalf("phase = %s, want %s (not conflict)", eng.Status().Phase, syncstate.PhaseNewerApp)
			}
			if c, _ := st.LoadConflict(scope); c != nil {
				t.Fatalf("unexpected conflict checkpoint after race: %+v", c.Checkpoint.ID)
			}
			afterJSON, _ := local.ExportRedactedJSON()
			if !bytes.Equal(localWithEdit, afterJSON) {
				t.Fatal("local data was modified")
			}
		})
	}
}

func TestRecordAckDoesNotSkipUnseenSequences(t *testing.T) {
	cur := WorkspaceCursor{AppliedSeq: 2}
	cur.RecordAck("c-gap", 4)
	if cur.AppliedSeq != 2 {
		t.Fatalf("AppliedSeq jumped across gap to %d, want 2", cur.AppliedSeq)
	}
	if !cur.HasAcked("c-gap") {
		t.Fatal("expected c-gap to be recorded in AckedChangeIDs")
	}
	cur.RecordAck("c-next", 3)
	if cur.AppliedSeq != 3 {
		t.Fatalf("AppliedSeq = %d, want 3 for contiguous seq", cur.AppliedSeq)
	}
}

// After this device is updated to a CashFlux release that understands the
// server's schema/batch version, opening the same saved StateStore clears
// PhaseNewerApp on its own and pushes the waiting local changes out.
func TestAfterUpdateWaitingChangesGoOutAndNewerAppClears(t *testing.T) {
	ctx := context.Background()
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-default"}
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	t.Run("higher-schema-version", func(t *testing.T) {
		origSchema := supportedSchemaVersion
		t.Cleanup(func() { supportedSchemaVersion = origSchema })

		srv, cipher := newMemBlobSyncServer(), &fakeCipher{}
		// Server holds a real SchemaVersion snapshot written by a newer device.
		remoteSeed := newSQLiteLocalAdapter(t)
		seedHousehold(t, remoteSeed.db)
		_ = remoteSeed.db.PutAccount(domain.Account{ID: "acc-remote", Name: "Remote V2", Class: domain.ClassAsset, Type: domain.AccountType("checking"), Currency: "USD"})
		remoteSnapJSON, err := remoteSeed.ExportRedactedJSON()
		if err != nil {
			t.Fatal(err)
		}
		snapBatch, err := (ChangeBatch{
			Version: BatchFormatVersion, ChangeID: "chg-remote-snap",
			WorkspaceID: scope.WorkspaceID, DeviceID: "new-dev",
			Kind: BatchKindSnapshot, SnapshotJSON: remoteSnapJSON, CreatedAt: now,
		}).Encode()
		if err != nil {
			t.Fatal(err)
		}
		encBatch, _ := cipher.Encrypt(ctx, snapBatch)
		encSnap, _ := cipher.Encrypt(ctx, remoteSnapJSON)
		_, _ = srv.AppendChanges(ctx, backendrpc.AppendChangesRequest{
			Workspace: scope.WorkspaceID,
			Changes:   []backendrpc.BlobChange{{ChangeID: "chg-remote-snap", DeviceID: "new-dev", Blob: encBatch}},
		})
		_, _ = srv.PutSnapshot(ctx, backendrpc.PutSnapshotRequest{
			Workspace: scope.WorkspaceID, CoversSeq: 1, Blob: encSnap,
		})

		// Local device runs an older build (supportedSchemaVersion = SchemaVersion - 1)
		// with an unsent local edit queued in its durable StateStore.
		local, st := newSQLiteLocalAdapter(t), newMemStateStore()
		seedHousehold(t, local.db)
		delta := captureDelta(t, local.db, func() {
			_ = local.db.PutAccount(domain.Account{ID: "acc-waiting", Name: "Waiting Local", Class: domain.ClassAsset, Type: domain.AccountType("savings"), Currency: "USD"})
		})
		supportedSchemaVersion = store.SchemaVersion - 1
		preserve := func(context.Context, StoredConflict, []byte) error { return nil }
		oldEng, err := New(Config{
			Scope:            scope,
			DeviceID:         "dev-1",
			Now:              func() time.Time { return now },
			HasLocalDataset:  func() bool { return true },
			PreserveConflict: preserve,
		}, srv, cipher, local, st)
		if err != nil {
			t.Fatal(err)
		}
		if err := oldEng.EnqueueRecords("chg-waiting-local", delta); err != nil {
			t.Fatal(err)
		}

		// Before update: refused with ErrNewerApp, nothing pushed, waiting change stays queued.
		if err := oldEng.SyncOnce(ctx); !errors.Is(err, ErrNewerApp) {
			t.Fatalf("before update SyncOnce err = %v, want ErrNewerApp", err)
		}
		if oldEng.Status().Phase != syncstate.PhaseNewerApp {
			t.Fatalf("before update phase = %s, want %s", oldEng.Status().Phase, syncstate.PhaseNewerApp)
		}
		if srv.head[scope.WorkspaceID] != 1 {
			t.Fatalf("before update pushed to server: head=%d, want 1", srv.head[scope.WorkspaceID])
		}
		if outbox, _ := st.LoadOutbox(); len(OutboxForScope(outbox, scope)) != 1 {
			t.Fatalf("before update outbox = %d, want 1", len(OutboxForScope(outbox, scope)))
		}

		// Update this device to the higher SchemaVersion and open the SAME saved StateStore.
		supportedSchemaVersion = store.SchemaVersion
		upgradedEng, err := New(Config{
			Scope:            scope,
			DeviceID:         "dev-1",
			Now:              func() time.Time { return now.Add(time.Minute) },
			HasLocalDataset:  func() bool { return true },
			PreserveConflict: preserve,
		}, srv, cipher, local, st)
		if err != nil {
			t.Fatal(err)
		}
		// Even if the UI/engine starts in PhaseNewerApp, a successful SyncOnce clears it.
		upgradedEng.setStatus(StatusSnapshot{Phase: syncstate.PhaseNewerApp, Pending: 1}, true)

		if err := upgradedEng.SyncOnce(ctx); err != nil {
			t.Fatalf("after update SyncOnce err = %v, want nil", err)
		}
		status := upgradedEng.Status()
		if status.Phase != syncstate.PhaseSynced || status.Pending != 0 || status.Message != "" {
			t.Fatalf("after update status = %+v, want PhaseSynced pending=0 empty message", status)
		}
		if outbox, _ := st.LoadOutbox(); len(OutboxForScope(outbox, scope)) != 0 {
			t.Fatalf("after update outbox still has %d entries", len(OutboxForScope(outbox, scope)))
		}
		if srv.head[scope.WorkspaceID] <= 1 {
			t.Fatalf("after update waiting change did not go out: head=%d", srv.head[scope.WorkspaceID])
		}
		// Verify the waiting local account actually reached the server.
		snapResp, err := srv.GetSnapshot(ctx, backendrpc.GetSnapshotRequest{Workspace: scope.WorkspaceID})
		if err != nil || !snapResp.Found {
			t.Fatalf("GetSnapshot after update: found=%v err=%v", snapResp.Found, err)
		}
		plain, err := cipher.Decrypt(ctx, snapResp.Blob)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(plain, []byte("acc-waiting")) {
			t.Fatalf("server snapshot after update missing waiting local account")
		}
	})

	t.Run("higher-batch-format-version-auto-merges-and-pushes", func(t *testing.T) {
		origBatch := supportedBatchVersion
		t.Cleanup(func() { supportedBatchVersion = origBatch })

		srv, cipher := newMemBlobSyncServer(), &fakeCipher{}
		local, st := newSQLiteLocalAdapter(t), newMemStateStore()
		seedHousehold(t, local.db)
		eng, err := New(Config{Scope: scope, DeviceID: "dev-1", Now: func() time.Time { return now }}, srv, cipher, local, st)
		if err != nil {
			t.Fatal(err)
		}
		if err := eng.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}

		// Another device writes a real BatchFormatVersion=1 non-overlapping record batch.
		remoteDB := newSQLiteLocalAdapter(t)
		seedHousehold(t, remoteDB.db)
		remoteDelta := captureDelta(t, remoteDB.db, func() {
			_ = remoteDB.db.PutAccount(domain.Account{ID: "acc-remote-b", Name: "Remote Batch", Class: domain.ClassAsset, Type: domain.AccountType("checking"), Currency: "USD"})
		})
		rawRemote, err := (ChangeBatch{
			Version: BatchFormatVersion, ChangeID: "chg-remote-rec",
			WorkspaceID: scope.WorkspaceID, DeviceID: "new-dev",
			Kind: BatchKindRecords, Changes: remoteDelta, CreatedAt: now,
		}).Encode()
		if err != nil {
			t.Fatal(err)
		}
		encRemote, _ := cipher.Encrypt(ctx, rawRemote)
		_, _ = srv.AppendChanges(ctx, backendrpc.AppendChangesRequest{
			Workspace: scope.WorkspaceID,
			Changes:   []backendrpc.BlobChange{{ChangeID: "chg-remote-rec", DeviceID: "new-dev", Blob: encRemote}},
		})

		// Local device queues a waiting edit while on an older batch version.
		localDelta := captureDelta(t, local.db, func() {
			_ = local.db.PutAccount(domain.Account{ID: "acc-local-b", Name: "Waiting Batch", Class: domain.ClassAsset, Type: domain.AccountType("savings"), Currency: "USD"})
		})
		if err := eng.EnqueueRecords("chg-local-b", localDelta); err != nil {
			t.Fatal(err)
		}
		supportedBatchVersion = BatchFormatVersion - 1

		if err := eng.SyncOnce(ctx); !errors.Is(err, ErrNewerApp) {
			t.Fatalf("before update SyncOnce err = %v, want ErrNewerApp", err)
		}
		if eng.Status().Phase != syncstate.PhaseNewerApp {
			t.Fatalf("before update phase = %s, want %s", eng.Status().Phase, syncstate.PhaseNewerApp)
		}
		headBeforeUpdate := srv.head[scope.WorkspaceID]

		// Update batch format support and reopen the SAME saved state.
		supportedBatchVersion = BatchFormatVersion
		upgraded, err := New(Config{Scope: scope, DeviceID: "dev-1", Now: func() time.Time { return now.Add(time.Minute) }}, srv, cipher, local, st)
		if err != nil {
			t.Fatal(err)
		}
		upgraded.setStatus(StatusSnapshot{Phase: syncstate.PhaseNewerApp, Pending: 1}, true)

		if err := upgraded.SyncOnce(ctx); err != nil {
			t.Fatalf("after update SyncOnce err = %v, want nil", err)
		}
		status := upgraded.Status()
		if status.Phase != syncstate.PhaseSynced || status.Pending != 0 {
			t.Fatalf("after update status = %+v, want PhaseSynced pending=0", status)
		}
		if srv.head[scope.WorkspaceID] != headBeforeUpdate+1 {
			t.Fatalf("after update server head = %d, want %d", srv.head[scope.WorkspaceID], headBeforeUpdate+1)
		}
		localAfter, _ := local.ExportRedactedJSON()
		if !bytes.Contains(localAfter, []byte("acc-remote-b")) || !bytes.Contains(localAfter, []byte("acc-local-b")) {
			t.Fatal("after update local household should hold both remote and waiting local accounts")
		}
	})
}

// When another device appends a normal change between this device's pull and
// push, SyncOnce pulls and pushes again in the same run without ever entering
// PhaseError, and both changes end up on the server.
func TestConcurrentHeadMismatchRetriesWithoutError(t *testing.T) {
	ctx := context.Background()
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-default"}
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	srv, cipher := newMemBlobSyncServer(), &fakeCipher{}
	spy := &spyTransport{Transport: srv}
	local, st := newSQLiteLocalAdapter(t), newMemStateStore()
	seedHousehold(t, local.db)

	var seen []StatusSnapshot
	eng, err := New(Config{
		Scope:    scope,
		DeviceID: "dev-a",
		Now:      func() time.Time { return now },
		OnStatus: func(s StatusSnapshot) { seen = append(seen, s) },
	}, spy, cipher, local, st)
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	seen = nil
	baseSeq := eng.Status().AppliedSeq

	localDelta := captureDelta(t, local.db, func() {
		_ = local.db.PutAccount(domain.Account{ID: "acc-dev-a", Name: "From A", Class: domain.ClassAsset, Type: domain.AccountType("checking"), Currency: "USD"})
	})
	if err := eng.EnqueueRecords("chg-dev-a", localDelta); err != nil {
		t.Fatal(err)
	}

	otherDB := newSQLiteLocalAdapter(t)
	seedHousehold(t, otherDB.db)
	otherDelta := captureDelta(t, otherDB.db, func() {
		_ = otherDB.db.PutAccount(domain.Account{ID: "acc-dev-b", Name: "From B", Class: domain.ClassAsset, Type: domain.AccountType("savings"), Currency: "USD"})
	})
	otherRaw, err := (ChangeBatch{
		Version: BatchFormatVersion, ChangeID: "chg-dev-b",
		WorkspaceID: scope.WorkspaceID, DeviceID: "dev-b",
		Kind: BatchKindRecords, Changes: otherDelta, CreatedAt: now,
	}).Encode()
	if err != nil {
		t.Fatal(err)
	}
	otherEnc, _ := cipher.Encrypt(ctx, otherRaw)

	// Device B appends strictly between Device A's pull and push.
	spy.beforeAppend = func() {
		_, _ = srv.AppendChanges(ctx, backendrpc.AppendChangesRequest{
			Workspace: scope.WorkspaceID,
			Changes:   []backendrpc.BlobChange{{ChangeID: "chg-dev-b", DeviceID: "dev-b", Blob: otherEnc}},
		})
	}

	if err := eng.SyncOnce(ctx); err != nil {
		t.Fatalf("SyncOnce err = %v, want nil", err)
	}
	for _, s := range seen {
		if s.Phase == syncstate.PhaseError {
			t.Fatalf("status entered PhaseError during normal concurrent save: %+v", s)
		}
	}
	if eng.Status().Phase != syncstate.PhaseSynced || eng.NextRetryDelay() != 0 {
		t.Fatalf("final status = %+v retryDelay=%v, want synced with zero failures", eng.Status(), eng.NextRetryDelay())
	}
	if srv.head[scope.WorkspaceID] != baseSeq+2 {
		t.Fatalf("server head = %d, want %d (both device B and device A)", srv.head[scope.WorkspaceID], baseSeq+2)
	}
	listed, err := srv.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: scope.WorkspaceID, Since: baseSeq, Limit: 10})
	if err != nil || len(listed.Changes) != 2 {
		t.Fatalf("server changes since %d: len=%d err=%v, want 2", baseSeq, len(listed.Changes), err)
	}
	gotIDs := map[string]bool{}
	for _, ch := range listed.Changes {
		gotIDs[ch.ChangeID] = true
	}
	if !gotIDs["chg-dev-a"] || !gotIDs["chg-dev-b"] {
		t.Fatalf("server missing change(s): got %v", gotIDs)
	}
	localAfter, _ := local.ExportRedactedJSON()
	if !bytes.Contains(localAfter, []byte("acc-dev-a")) || !bytes.Contains(localAfter, []byte("acc-dev-b")) {
		t.Fatal("local household missing one of the two concurrent changes")
	}
}

// If another device keeps appending on every retry round, SyncOnce stops after
// the bounded rounds and waits for the normal retry with a plain message (no
// internal "syncengine:" or RPC text).
func TestRepeatedHeadMismatchWaitsWithPlainRetryMessage(t *testing.T) {
	ctx := context.Background()
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-default"}
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	srv, cipher := newMemBlobSyncServer(), &fakeCipher{}
	spy := &spyTransport{Transport: srv}
	local, st := newSQLiteLocalAdapter(t), newMemStateStore()
	seedHousehold(t, local.db)
	eng, err := New(Config{Scope: scope, DeviceID: "dev-a", Now: func() time.Time { return now }}, spy, cipher, local, st)
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	localDelta := captureDelta(t, local.db, func() {
		_ = local.db.PutAccount(domain.Account{ID: "acc-wait", Name: "Wait", Class: domain.ClassAsset, Type: domain.AccountType("checking"), Currency: "USD"})
	})
	if err := eng.EnqueueRecords("chg-wait", localDelta); err != nil {
		t.Fatal(err)
	}

	var round int
	var arm func()
	arm = func() {
		spy.beforeAppend = func() {
			round++
			otherDB := newSQLiteLocalAdapter(t)
			seedHousehold(t, otherDB.db)
			id := fmt.Sprintf("acc-contend-%d", round)
			d := captureDelta(t, otherDB.db, func() {
				_ = otherDB.db.PutAccount(domain.Account{ID: id, Name: id, Class: domain.ClassAsset, Type: domain.AccountType("savings"), Currency: "USD"})
			})
			raw, _ := (ChangeBatch{
				Version: BatchFormatVersion, ChangeID: fmt.Sprintf("chg-contend-%d", round),
				WorkspaceID: scope.WorkspaceID, DeviceID: "dev-b",
				Kind: BatchKindRecords, Changes: d, CreatedAt: now,
			}).Encode()
			enc, _ := cipher.Encrypt(ctx, raw)
			_, _ = srv.AppendChanges(ctx, backendrpc.AppendChangesRequest{
				Workspace: scope.WorkspaceID,
				Changes:   []backendrpc.BlobChange{{ChangeID: fmt.Sprintf("chg-contend-%d", round), DeviceID: "dev-b", Blob: enc}},
			})
			arm()
		}
	}
	arm()

	err = eng.SyncOnce(ctx)
	if !errors.Is(err, ErrHeadMismatch) {
		t.Fatalf("SyncOnce err = %v, want ErrHeadMismatch", err)
	}
	if round < 2 {
		t.Fatalf("expected multiple retry rounds before waiting, got %d", round)
	}
	status := eng.Status()
	if status.NextRetryAt.IsZero() {
		t.Fatalf("expected NextRetryAt to be scheduled, status=%+v", status)
	}
	if status.Message == "" || bytes.Contains([]byte(status.Message), []byte("syncengine:")) || bytes.Contains([]byte(status.Message), []byte("workspace head")) {
		t.Fatalf("status message must be plain user-facing text, got %q", status.Message)
	}
}
