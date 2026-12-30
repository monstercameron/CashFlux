// SPDX-License-Identifier: MIT

package syncengine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncstate"
)

// memBlobSyncServer simulates the v2 cashflux.v2.BlobSync server in memory
// with exact gap-free sequencing, ChangeID idempotency, and snapshot retention.
type memBlobSyncServer struct {
	mu          sync.Mutex
	changes     map[string][]backendrpc.BlobChange
	byChangeID  map[string]map[string]int64
	head        map[string]int64
	snapshots   map[string]backendrpc.GetSnapshotResponse
	failAppends int
	dropReply   bool // commits on server then returns transport error
}

type unreadableOutboxState struct{ StateStore }

func (unreadableOutboxState) LoadOutbox() ([]OutboxEntry, error) {
	return nil, errors.New("queue cannot be read")
}

func TestUnreadableQueueStopsSyncAndPreservesPendingStatus(t *testing.T) {
	scope := conflictcheckpoint.Scope{ServerID: "server", AccountID: "account", WorkspaceID: "workspace"}
	server := newMemBlobSyncServer()
	engine, err := New(Config{Scope: scope, DeviceID: "device"}, server, &fakeCipher{}, newSQLiteLocalAdapter(t), unreadableOutboxState{newMemStateStore()})
	if err != nil {
		t.Fatal(err)
	}
	engine.setStatus(StatusSnapshot{Phase: syncstate.PhaseConflict, Pending: 453}, true)
	if err := engine.SyncOnce(context.Background()); err == nil {
		t.Fatal("unreadable queue was accepted")
	}
	status := engine.Status()
	if status.Phase != syncstate.PhaseError || status.Pending != 453 || status.Message != "queue cannot be read" {
		t.Fatalf("status = %+v", status)
	}
	if server.head[scope.WorkspaceID] != 0 {
		t.Fatal("sync published changes despite unreadable state")
	}
}

type offlineBlockingTransport struct {
	Transport
	started chan struct{}
}

func (t *offlineBlockingTransport) ListChanges(ctx context.Context, _ backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
	close(t.started)
	<-ctx.Done()
	return backendrpc.ListChangesResponse{}, ctx.Err()
}

type reconnectRaceTransport struct {
	Transport
	started, release, retried chan struct{}
	mu                        sync.Mutex
	calls                     int
}

func (t *reconnectRaceTransport) ListChanges(ctx context.Context, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
	t.mu.Lock()
	t.calls++
	n := t.calls
	t.mu.Unlock()
	if n == 1 {
		close(t.started)
		<-ctx.Done()
		<-t.release
		return backendrpc.ListChangesResponse{}, ctx.Err()
	}
	if n == 2 {
		close(t.retried)
	}
	return t.Transport.ListChanges(ctx, req)
}

func TestReconnectDuringCancellationRunsPendingSync(t *testing.T) {
	scope := conflictcheckpoint.Scope{ServerID: "server", AccountID: "account", WorkspaceID: "workspace"}
	transport := &reconnectRaceTransport{Transport: newMemBlobSyncServer(), started: make(chan struct{}), release: make(chan struct{}), retried: make(chan struct{})}
	engine, err := New(Config{Scope: scope, DeviceID: "device"}, transport, &fakeCipher{}, newSQLiteLocalAdapter(t), newMemStateStore())
	if err != nil {
		t.Fatal(err)
	}
	finished := make(chan error, 1)
	go func() { finished <- engine.RequestSync(context.Background()) }()
	select {
	case <-transport.started:
	case <-time.After(5 * time.Second):
		t.Fatal("sync did not start")
	}
	engine.NotifyOffline()
	engine.NotifyOnline()
	if err := engine.RequestSync(context.Background()); err != nil {
		t.Fatal(err)
	}
	close(transport.release)
	select {
	case <-transport.retried:
	case <-time.After(5 * time.Second):
		t.Fatal("reconnect request was lost")
	}
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
}

func TestOfflineCancelsInFlightSyncSoEditsCanQueue(t *testing.T) {
	scope := conflictcheckpoint.Scope{ServerID: "server", AccountID: "account", WorkspaceID: "workspace"}
	state, local := newMemStateStore(), newSQLiteLocalAdapter(t)
	transport := &offlineBlockingTransport{Transport: newMemBlobSyncServer(), started: make(chan struct{})}
	engine, err := New(Config{Scope: scope, DeviceID: "device"}, transport, &fakeCipher{}, local, state)
	if err != nil {
		t.Fatal(err)
	}
	finished := make(chan error, 1)
	go func() { finished <- engine.RequestSync(context.Background()) }()
	select {
	case <-transport.started:
	case <-time.After(5 * time.Second):
		t.Fatal("sync did not start")
	}
	engine.NotifyOffline()
	queued := make(chan error, 1)
	go func() {
		queued <- engine.EnqueueRecords("offline-edit", []store.RecordChange{{Table: "transactions", ID: "new", After: []byte(`{"id":"new"}`)}})
	}()
	select {
	case err := <-queued:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("offline edit blocked behind network sync")
	}
	if err := <-finished; !errors.Is(err, context.Canceled) {
		t.Fatalf("sync error = %v", err)
	}
	outbox, err := state.LoadOutbox()
	if err != nil || len(outbox) != 1 || outbox[0].ChangeID != "offline-edit" {
		t.Fatalf("offline edit was not retained: %+v %v", outbox, err)
	}
	if engine.Status().Phase != syncstate.PhaseOffline {
		t.Fatalf("status = %s", engine.Status().Phase)
	}
}

func TestClientAuthorityPreservesCopiesBeforePublishing(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprintf("preservation_failure=%v", fail), func(t *testing.T) {
			scope := conflictcheckpoint.Scope{ServerID: "server", AccountID: "account", WorkspaceID: "workspace"}
			server, state, local := newMemBlobSyncServer(), newMemStateStore(), newSQLiteLocalAdapter(t)
			seedHousehold(t, local.db)
			old, err := local.ExportRedactedJSON()
			if err != nil {
				t.Fatal(err)
			}
			conflict := StoredConflict{Checkpoint: conflictcheckpoint.Checkpoint{ID: "conflict", Scope: scope, State: conflictcheckpoint.StateKept}, LocalJSON: old, ServerJSON: old}
			if err := state.SaveConflict(conflict); err != nil {
				t.Fatal(err)
			}
			if err := local.db.PutTransaction(domain.Transaction{ID: "late", AccountID: "acc-1", Desc: "After conflict"}); err != nil {
				t.Fatal(err)
			}
			called := false
			engine, err := New(Config{Scope: scope, DeviceID: "device", PreserveConflict: func(_ context.Context, got StoredConflict, current []byte) error {
				called = true
				if got.Checkpoint.ID != "conflict" || !bytes.Contains(current, []byte("After conflict")) {
					t.Fatal("did not receive both conflict and current client copy")
				}
				if fail {
					return errors.New("archive failed")
				}
				return nil
			}}, server, &fakeCipher{}, local, state)
			if err != nil {
				t.Fatal(err)
			}
			if err := engine.EnqueueRecords("pending", []store.RecordChange{{Table: "transactions", ID: "late", After: []byte(`{"id":"late"}`)}}); err != nil {
				t.Fatal(err)
			}
			err = engine.SyncOnce(context.Background())
			if !called {
				t.Fatal("preservation was not attempted")
			}
			if fail {
				if err == nil || engine.Status().Phase != syncstate.PhaseConflict {
					t.Fatalf("expected paused conflict, got %v %+v", err, engine.Status())
				}
				out, _ := state.LoadOutbox()
				retained, _ := state.LoadConflict(scope)
				if len(out) != 1 || retained == nil || server.head[scope.WorkspaceID] != 0 {
					t.Fatal("failed archive changed pending or server data")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if local.snapshotCount != 0 {
				t.Fatal("client copy was replaced")
			}
			if saved, _ := state.LoadConflict(scope); saved != nil {
				t.Fatal("successful conflict was not resolved")
			}
			if server.head[scope.WorkspaceID] == 0 {
				t.Fatal("client snapshot was not published")
			}
		})
	}
}

func TestClientAuthorityKeepsConflictWhenClientChangesDuringPreservation(t *testing.T) {
	scope := conflictcheckpoint.Scope{ServerID: "server", AccountID: "account", WorkspaceID: "workspace"}
	server, state, local := newMemBlobSyncServer(), newMemStateStore(), newSQLiteLocalAdapter(t)
	seedHousehold(t, local.db)
	snapshot, err := local.ExportRedactedJSON()
	if err != nil {
		t.Fatal(err)
	}
	if err := state.SaveConflict(StoredConflict{Checkpoint: conflictcheckpoint.Checkpoint{ID: "conflict", Scope: scope, State: conflictcheckpoint.StateKept}, LocalJSON: snapshot, ServerJSON: snapshot}); err != nil {
		t.Fatal(err)
	}
	engine, err := New(Config{Scope: scope, DeviceID: "device", LocalRevision: local.db.Rev, PreserveConflict: func(context.Context, StoredConflict, []byte) error {
		return local.db.PutTransaction(domain.Transaction{ID: "during-archive", AccountID: "acc-1", Desc: "New edit"})
	}}, server, &fakeCipher{}, local, state)
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.EnqueueRecords("pending", []store.RecordChange{{Table: "transactions", ID: "pending", After: []byte(`{"id":"pending"}`)}}); err != nil {
		t.Fatal(err)
	}
	if err := engine.SyncOnce(context.Background()); err == nil {
		t.Fatal("expected retry after an edit during preservation")
	}
	out, _ := state.LoadOutbox()
	conflict, _ := state.LoadConflict(scope)
	if len(out) != 1 || conflict == nil || server.head[scope.WorkspaceID] != 0 {
		t.Fatal("edit during preservation changed pending or server data")
	}
}

func TestClientAuthorityProtectsExistingClientOnFirstPull(t *testing.T) {
	scope := conflictcheckpoint.Scope{ServerID: "server", AccountID: "account", WorkspaceID: "workspace"}
	server := newMemBlobSyncServer()
	remote := newSQLiteLocalAdapter(t)
	seedHousehold(t, remote.db)
	remoteEngine, err := New(Config{Scope: scope, DeviceID: "remote"}, server, &fakeCipher{}, remote, newMemStateStore())
	if err != nil {
		t.Fatal(err)
	}
	if err := remoteEngine.SyncOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	local := newSQLiteLocalAdapter(t)
	seedHousehold(t, local.db)
	if err := local.db.PutTransaction(domain.Transaction{ID: "client-only", AccountID: "acc-1", Desc: "Client only"}); err != nil {
		t.Fatal(err)
	}
	state := newMemStateStore()
	engine, err := New(Config{Scope: scope, DeviceID: "local", HasLocalDataset: func() bool { return true }, PreserveConflict: func(context.Context, StoredConflict, []byte) error { return errors.New("cannot preserve") }}, server, &fakeCipher{}, local, state)
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.SyncOnce(context.Background()); err == nil {
		t.Fatal("expected failed protection")
	}
	if local.snapshotCount != 0 {
		t.Fatal("server snapshot replaced an established client")
	}
	if _, ok, _ := local.db.GetTransaction("client-only"); !ok {
		t.Fatal("existing client transaction was lost")
	}
	if conflict, _ := state.LoadConflict(scope); conflict == nil {
		t.Fatal("unresolved conflict was lost")
	}
}

func TestClientAuthorityProtectsEstablishedClientFromServerOnlyChanges(t *testing.T) {
	for _, truncated := range []bool{false, true} {
		for _, archiveFails := range []bool{false, true} {
			t.Run(fmt.Sprintf("truncated=%t/archive_fails=%t", truncated, archiveFails), func(t *testing.T) {
				scope := conflictcheckpoint.Scope{ServerID: "server", AccountID: "account", WorkspaceID: "workspace"}
				server, remote, local, state := newMemBlobSyncServer(), newSQLiteLocalAdapter(t), newSQLiteLocalAdapter(t), newMemStateStore()
				seedHousehold(t, remote.db)
				seedHousehold(t, local.db)
				remoteEngine, err := New(Config{Scope: scope, DeviceID: "remote", SnapshotInterval: 1}, server, &fakeCipher{}, remote, newMemStateStore())
				if err != nil {
					t.Fatal(err)
				}
				if err := remoteEngine.SyncOnce(context.Background()); err != nil {
					t.Fatal(err)
				}
				base := server.head[scope.WorkspaceID]
				if err := state.SaveCursor(WorkspaceCursor{ServerID: scope.ServerID, AccountID: scope.AccountID, WorkspaceID: scope.WorkspaceID, AppliedSeq: base, SnapshotSeq: base}); err != nil {
					t.Fatal(err)
				}
				changes := captureDelta(t, remote.db, func() {
					row, ok, err := remote.db.GetTransaction("tx-1")
					if err != nil || !ok {
						t.Fatalf("load remote row: %v", err)
					}
					row.Desc = "server-only edit"
					if err := remote.db.PutTransaction(row); err != nil {
						t.Fatal(err)
					}
				})
				if err := remoteEngine.EnqueueRecords("server-only", changes); err != nil {
					t.Fatal(err)
				}
				if err := remoteEngine.SyncOnce(context.Background()); err != nil {
					t.Fatal(err)
				}
				before := server.head[scope.WorkspaceID]
				if truncated {
					server.pruneBefore(scope.WorkspaceID, before)
				}
				archived := false
				engine, err := New(Config{Scope: scope, DeviceID: "client", HasLocalDataset: func() bool { return true }, PreserveConflict: func(_ context.Context, conflict StoredConflict, current []byte) error {
					archived = true
					if !bytes.Contains(conflict.ServerJSON, []byte("server-only edit")) || bytes.Contains(current, []byte("server-only edit")) {
						return errors.New("conflict copies are not distinct")
					}
					if archiveFails {
						return errors.New("archive unavailable")
					}
					return nil
				}}, server, &fakeCipher{}, local, state)
				if err != nil {
					t.Fatal(err)
				}
				err = engine.SyncOnce(context.Background())
				if !archived {
					t.Fatal("server-only change was not preserved")
				}
				if archiveFails != (err != nil) {
					t.Fatalf("unexpected sync result: %v", err)
				}
				row, ok, err := local.db.GetTransaction("tx-1")
				if err != nil || !ok || row.Desc != "Market" || local.liveApplyCount != 0 || local.snapshotCount != 0 {
					t.Fatalf("server change replaced client data: %+v %v", row, err)
				}
				if archiveFails {
					if conflict, _ := state.LoadConflict(scope); conflict == nil || server.head[scope.WorkspaceID] != before {
						t.Fatal("failed preservation changed server or discarded conflict")
					}
				} else if server.head[scope.WorkspaceID] <= before {
					t.Fatal("client snapshot was not published")
				}
			})
		}
	}
}

func TestClientAuthorityAcknowledgesIdenticalServerCopiesWithoutRepublishing(t *testing.T) {
	for _, truncated := range []bool{false, true} {
		t.Run(fmt.Sprintf("truncated=%t", truncated), func(t *testing.T) {
			scope := conflictcheckpoint.Scope{ServerID: "server", AccountID: "account", WorkspaceID: "workspace"}
			server, remote, local, state := newMemBlobSyncServer(), newSQLiteLocalAdapter(t), newSQLiteLocalAdapter(t), newMemStateStore()
			seedHousehold(t, remote.db)
			seedHousehold(t, local.db)
			remoteEngine, err := New(Config{Scope: scope, DeviceID: "remote", SnapshotInterval: 1}, server, &fakeCipher{}, remote, newMemStateStore())
			if err != nil {
				t.Fatal(err)
			}
			if err := remoteEngine.SyncOnce(context.Background()); err != nil {
				t.Fatal(err)
			}
			base := server.head[scope.WorkspaceID]
			if err := state.SaveCursor(WorkspaceCursor{ServerID: scope.ServerID, AccountID: scope.AccountID, WorkspaceID: scope.WorkspaceID, AppliedSeq: base, SnapshotSeq: base}); err != nil {
				t.Fatal(err)
			}
			identical, err := remote.ExportRedactedJSON()
			if err != nil {
				t.Fatal(err)
			}
			if err := remoteEngine.EnqueueSnapshot("identical", identical); err != nil {
				t.Fatal(err)
			}
			if err := remoteEngine.SyncOnce(context.Background()); err != nil {
				t.Fatal(err)
			}
			head := server.head[scope.WorkspaceID]
			if truncated {
				server.pruneBefore(scope.WorkspaceID, head)
			}
			archived := false
			engine, err := New(Config{Scope: scope, DeviceID: "client", HasLocalDataset: func() bool { return true }, PreserveConflict: func(context.Context, StoredConflict, []byte) error { archived = true; return nil }}, server, &fakeCipher{}, local, state)
			if err != nil {
				t.Fatal(err)
			}
			if err := engine.SyncOnce(context.Background()); err != nil {
				t.Fatal(err)
			}
			cursor, _ := state.LoadCursor(scope)
			if archived || server.head[scope.WorkspaceID] != head || cursor.AppliedSeq != head || local.liveApplyCount != 0 || local.snapshotCount != 0 {
				t.Fatal("identical server copy caused a replacement or republish")
			}
		})
	}
}

func TestClientComparisonRetriesIfLocalDataChanges(t *testing.T) {
	scope := conflictcheckpoint.Scope{ServerID: "server", AccountID: "account", WorkspaceID: "workspace"}
	local := newSQLiteLocalAdapter(t)
	seedHousehold(t, local.db)
	engine, err := New(Config{Scope: scope, DeviceID: "client", LocalRevision: local.db.Rev, SnapshotsEquivalent: func(context.Context, []byte, []byte) (bool, error) {
		if err := local.db.PutTransaction(domain.Transaction{ID: "late", AccountID: "acc-1", Desc: "new edit"}); err != nil {
			return false, err
		}
		return true, nil
	}}, newMemBlobSyncServer(), &fakeCipher{}, local, newMemStateStore())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := engine.compareCurrentClient(context.Background(), []byte(`{"schemaVersion":1}`)); err == nil {
		t.Fatal("a concurrent edit must prevent acknowledgment")
	}
}

func TestClientComparisonDoesNotAcknowledgeAfterCancellation(t *testing.T) {
	scope := conflictcheckpoint.Scope{ServerID: "server", AccountID: "account", WorkspaceID: "workspace"}
	local := newSQLiteLocalAdapter(t)
	seedHousehold(t, local.db)
	ctx, cancel := context.WithCancel(context.Background())
	engine, err := New(Config{Scope: scope, DeviceID: "client", SnapshotsEquivalent: func(context.Context, []byte, []byte) (bool, error) {
		cancel()
		return true, nil
	}}, newMemBlobSyncServer(), &fakeCipher{}, local, newMemStateStore())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := engine.compareCurrentClient(ctx, []byte(`{"schemaVersion":1}`)); !errors.Is(err, context.Canceled) {
		t.Fatalf("comparison returned %v, want cancellation", err)
	}
}

func TestClientAuthorityDoesNotOscillateBetweenDifferentClients(t *testing.T) {
	scope := conflictcheckpoint.Scope{ServerID: "server", AccountID: "account", WorkspaceID: "workspace"}
	server, seed, one, two := newMemBlobSyncServer(), newSQLiteLocalAdapter(t), newSQLiteLocalAdapter(t), newSQLiteLocalAdapter(t)
	seedHousehold(t, seed.db)
	seedHousehold(t, one.db)
	seedHousehold(t, two.db)
	seedEngine, err := New(Config{Scope: scope, DeviceID: "seed"}, server, &fakeCipher{}, seed, newMemStateStore())
	if err != nil {
		t.Fatal(err)
	}
	if err := seedEngine.SyncOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	base := server.head[scope.WorkspaceID]
	makeClient := func(device string, local *sqliteLocalAdapter) *Engine {
		state := newMemStateStore()
		if err := state.SaveCursor(WorkspaceCursor{ServerID: scope.ServerID, AccountID: scope.AccountID, WorkspaceID: scope.WorkspaceID, AppliedSeq: base, SnapshotSeq: base}); err != nil {
			t.Fatal(err)
		}
		engine, err := New(Config{Scope: scope, DeviceID: device, HasLocalDataset: func() bool { return true }, PreserveConflict: func(context.Context, StoredConflict, []byte) error { return nil }}, server, &fakeCipher{}, local, state)
		if err != nil {
			t.Fatal(err)
		}
		return engine
	}
	a, b := makeClient("a", one), makeClient("b", two)
	for _, pair := range []struct {
		label  string
		db     *store.SQLiteStore
		engine *Engine
	}{{"one", one.db, a}, {"two", two.db, b}} {
		changes := captureDelta(t, pair.db, func() {
			row, _, err := pair.db.GetTransaction("tx-1")
			if err != nil {
				t.Fatal(err)
			}
			row.Desc = pair.label
			if err := pair.db.PutTransaction(row); err != nil {
				t.Fatal(err)
			}
		})
		if err := pair.engine.EnqueueRecords(pair.label, changes); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 4; i++ {
		_ = a.SyncOnce(context.Background())
		_ = b.SyncOnce(context.Background())
	}
	head := server.head[scope.WorkspaceID]
	for i := 0; i < 4; i++ {
		_ = a.SyncOnce(context.Background())
		_ = b.SyncOnce(context.Background())
	}
	if after := server.head[scope.WorkspaceID]; after != head {
		t.Fatalf("different clients repeatedly republished: head advanced from %d to %d", head, after)
	}
	var paused *Engine
	for _, engine := range []*Engine{a, b} {
		conflict, err := engine.state.LoadConflict(scope)
		if err != nil {
			t.Fatal(err)
		}
		if conflict != nil && conflict.RequiresReview {
			paused = engine
		}
	}
	if paused == nil {
		t.Fatal("competing clients did not retain a conflict for review")
	}
	if paused.Status().Phase != syncstate.PhaseConflict {
		t.Fatal("competing client was not visibly paused")
	}
	if err := paused.ResolveKeepLocal(context.Background()); err != nil {
		t.Fatalf("explicit keep-local failed: %v", err)
	}
	if conflict, _ := paused.state.LoadConflict(scope); conflict != nil {
		t.Fatal("explicit choice did not clear the conflict")
	}
}

func TestClientAuthorityStopsWhenServerChangesDuringPreservation(t *testing.T) {
	scope := conflictcheckpoint.Scope{ServerID: "server", AccountID: "account", WorkspaceID: "workspace"}
	server, state, local := newMemBlobSyncServer(), newMemStateStore(), newSQLiteLocalAdapter(t)
	seedHousehold(t, local.db)
	current, err := local.ExportRedactedJSON()
	if err != nil {
		t.Fatal(err)
	}
	conflict := StoredConflict{Checkpoint: conflictcheckpoint.Checkpoint{ID: "conflict", Scope: scope, State: conflictcheckpoint.StateKept}, LocalJSON: current, ServerJSON: current}
	if err := state.SaveConflict(conflict); err != nil {
		t.Fatal(err)
	}
	cipher := &fakeCipher{}
	calls := 0
	engine, err := New(Config{Scope: scope, DeviceID: "local", PreserveConflict: func(ctx context.Context, _ StoredConflict, _ []byte) error {
		calls++
		batch := ChangeBatch{Version: BatchFormatVersion, ChangeID: "remote-change", WorkspaceID: scope.WorkspaceID, DeviceID: "remote", Kind: BatchKindRecords, Changes: []store.RecordChange{{Table: "transactions", ID: "remote-only", After: []byte(`{"id":"remote-only"}`)}}}
		raw, err := batch.Encode()
		if err != nil {
			return err
		}
		enc, err := cipher.Encrypt(ctx, raw)
		if err != nil {
			return err
		}
		_, err = server.AppendChanges(ctx, backendrpc.AppendChangesRequest{Workspace: scope.WorkspaceID, Changes: []backendrpc.BlobChange{{ChangeID: batch.ChangeID, DeviceID: batch.DeviceID, Blob: enc}}})
		return err
	}}, server, cipher, local, state)
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.SyncOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("preservation called %d times in one sync", calls)
	}
	if c, _ := state.LoadConflict(scope); c == nil {
		t.Fatal("newer remote conflict was silently overwritten")
	}
	if local.snapshotCount != 0 {
		t.Fatal("local data was replaced")
	}
}

func TestClientAuthorityPausesOnUnexpectedLargeDeletion(t *testing.T) {
	scope := conflictcheckpoint.Scope{ServerID: "server", AccountID: "account", WorkspaceID: "workspace"}
	server, state, local := newMemBlobSyncServer(), newMemStateStore(), newSQLiteLocalAdapter(t)
	seedHousehold(t, local.db)
	localJSON, err := local.ExportRedactedJSON()
	if err != nil {
		t.Fatal(err)
	}
	dataset, err := store.Import(localJSON)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 40; i++ {
		dataset.Transactions = append(dataset.Transactions, domain.Transaction{ID: fmt.Sprintf("server-%d", i), AccountID: "acc-1"})
	}
	serverJSON, err := store.Export(dataset)
	if err != nil {
		t.Fatal(err)
	}
	conflict := StoredConflict{Checkpoint: conflictcheckpoint.Checkpoint{ID: "conflict", Scope: scope, State: conflictcheckpoint.StateKept}, LocalJSON: localJSON, ServerJSON: serverJSON}
	if err := state.SaveConflict(conflict); err != nil {
		t.Fatal(err)
	}
	archived := false
	engine, err := New(Config{Scope: scope, DeviceID: "local", PreserveConflict: func(context.Context, StoredConflict, []byte) error { archived = true; return nil }}, server, &fakeCipher{}, local, state)
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.SyncOnce(context.Background()); err == nil {
		t.Fatal("large deletion was accepted")
	}
	if archived || server.head[scope.WorkspaceID] != 0 {
		t.Fatal("destructive replacement proceeded")
	}
	if c, _ := state.LoadConflict(scope); c == nil {
		t.Fatal("conflict was discarded")
	}
}

func newMemBlobSyncServer() *memBlobSyncServer {
	return &memBlobSyncServer{
		changes:    map[string][]backendrpc.BlobChange{},
		byChangeID: map[string]map[string]int64{},
		head:       map[string]int64{},
		snapshots:  map[string]backendrpc.GetSnapshotResponse{},
	}
}

func (s *memBlobSyncServer) AppendChanges(_ context.Context, req backendrpc.AppendChangesRequest) (backendrpc.AppendChangesResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failAppends > 0 {
		s.failAppends--
		return backendrpc.AppendChangesResponse{}, errors.New("transient network timeout")
	}
	if s.byChangeID[req.Workspace] == nil {
		s.byChangeID[req.Workspace] = map[string]int64{}
	}
	// As the real server: only a whole household by itself may be larger than 1 MiB, and it has to say
	// what it follows. See TestALargeHouseholdReachesTheServer in websync.
	if req.Snapshot && (len(req.Changes) != 1 || req.ExpectedHead == nil) {
		return backendrpc.AppendChangesResponse{}, errors.New("a snapshot requires one change with a known parent")
	}
	for _, ch := range req.Changes {
		if _, known := s.byChangeID[req.Workspace][ch.ChangeID]; !known && req.ExpectedHead != nil && *req.ExpectedHead != s.head[req.Workspace] {
			return backendrpc.AppendChangesResponse{Stale: true}, nil
		}
		if !req.Snapshot && len(ch.Blob) > 1<<20 {
			return backendrpc.AppendChangesResponse{}, errors.New("change blob exceeds configured size limit")
		}
	}
	seqs := make([]int64, len(req.Changes))
	for i, ch := range req.Changes {
		if existing, ok := s.byChangeID[req.Workspace][ch.ChangeID]; ok {
			seqs[i] = existing
			continue
		}
		s.head[req.Workspace]++
		seq := s.head[req.Workspace]
		ch.Seq = seq
		s.changes[req.Workspace] = append(s.changes[req.Workspace], ch)
		s.byChangeID[req.Workspace][ch.ChangeID] = seq
		seqs[i] = seq
	}
	if s.dropReply {
		s.dropReply = false
		return backendrpc.AppendChangesResponse{}, errors.New("connection reset after commit")
	}
	return backendrpc.AppendChangesResponse{Seqs: seqs}, nil
}

func (s *memBlobSyncServer) ListChanges(_ context.Context, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	limit := req.Limit
	if limit <= 0 {
		limit = 250
	}
	var out []backendrpc.BlobChange
	for _, ch := range s.changes[req.Workspace] {
		if ch.Seq > req.Since {
			out = append(out, ch)
			if len(out) >= limit {
				break
			}
		}
	}
	return backendrpc.ListChangesResponse{Changes: out, Head: s.head[req.Workspace]}, nil
}

func (s *memBlobSyncServer) PutSnapshot(_ context.Context, req backendrpc.PutSnapshotRequest) (backendrpc.PutSnapshotResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.snapshots[req.Workspace]
	if req.CoversSeq <= cur.CoversSeq || req.CoversSeq > s.head[req.Workspace] {
		return backendrpc.PutSnapshotResponse{Accepted: false}, nil
	}
	s.snapshots[req.Workspace] = backendrpc.GetSnapshotResponse{
		Found:     true,
		CoversSeq: req.CoversSeq,
		Blob:      append([]byte(nil), req.Blob...),
	}
	return backendrpc.PutSnapshotResponse{Accepted: true}, nil
}

func (s *memBlobSyncServer) GetSnapshot(_ context.Context, req backendrpc.GetSnapshotRequest) (backendrpc.GetSnapshotResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshots[req.Workspace], nil
}

func (s *memBlobSyncServer) pruneBefore(ws string, keepAfterSeq int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var kept []backendrpc.BlobChange
	for _, ch := range s.changes[ws] {
		if ch.Seq > keepAfterSeq {
			kept = append(kept, ch)
		}
	}
	s.changes[ws] = kept
}

type fakeCipher struct {
	readyErr error
	prefix   []byte
}

func (c *fakeCipher) Ready() error { return c.readyErr }
func (c *fakeCipher) Encrypt(_ context.Context, plain []byte) ([]byte, error) {
	if c.readyErr != nil {
		return nil, c.readyErr
	}
	p := c.prefix
	if len(p) == 0 {
		p = []byte("ENC:")
	}
	return append(append([]byte(nil), p...), plain...), nil
}
func (c *fakeCipher) Decrypt(_ context.Context, ct []byte) ([]byte, error) {
	if c.readyErr != nil {
		return nil, c.readyErr
	}
	p := c.prefix
	if len(p) == 0 {
		p = []byte("ENC:")
	}
	if !bytes.HasPrefix(ct, p) {
		return nil, ErrWrongPasscode
	}
	return append([]byte(nil), ct[len(p):]...), nil
}

type sqliteLocalAdapter struct {
	db             *store.SQLiteStore
	liveApplyCount int
	snapshotCount  int
}

func newSQLiteLocalAdapter(t *testing.T) *sqliteLocalAdapter {
	t.Helper()
	db, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return &sqliteLocalAdapter{db: db}
}

func (a *sqliteLocalAdapter) ExportRedactedJSON() ([]byte, error) { return exportJSONFromStore(a.db) }
func (a *sqliteLocalAdapter) Units() (currency.Units, error) {
	settings, err := a.db.GetSettings()
	return settings.TwoDecimals, err
}
func (a *sqliteLocalAdapter) ApplyRemoteChanges(changes []store.RecordChange, units currency.Units) error {
	a.liveApplyCount++
	return a.db.ReplayFrom(changes, units)
}
func (a *sqliteLocalAdapter) ApplyRemoteSnapshot(snapshotJSON []byte) error {
	a.snapshotCount++
	return loadJSONIntoStore(a.db, snapshotJSON)
}

type memStateStore struct {
	mu        sync.Mutex
	cursors   map[conflictcheckpoint.Scope]WorkspaceCursor
	outbox    []OutboxEntry
	conflicts map[conflictcheckpoint.Scope]*StoredConflict
}

func newMemStateStore() *memStateStore {
	return &memStateStore{
		cursors:   map[conflictcheckpoint.Scope]WorkspaceCursor{},
		conflicts: map[conflictcheckpoint.Scope]*StoredConflict{},
	}
}

func (m *memStateStore) LoadCursor(scope conflictcheckpoint.Scope) (WorkspaceCursor, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cursors[scope], nil
}
func (m *memStateStore) SaveCursor(c WorkspaceCursor) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cursors[c.Scope()] = c
	return nil
}
func (m *memStateStore) LoadOutbox() ([]OutboxEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]OutboxEntry, len(m.outbox))
	copy(out, m.outbox)
	return out, nil
}
func (m *memStateStore) SaveOutbox(entries []OutboxEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]OutboxEntry, len(entries))
	copy(out, entries)
	m.outbox = out
	return nil
}
func (m *memStateStore) LoadConflict(scope conflictcheckpoint.Scope) (*StoredConflict, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.conflicts[scope]
	if c == nil {
		return nil, nil
	}
	cp := *c
	return &cp, nil
}
func (m *memStateStore) SaveConflict(c StoredConflict) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := c
	m.conflicts[c.Checkpoint.Scope] = &cp
	return nil
}
func (m *memStateStore) ClearConflict(scope conflictcheckpoint.Scope) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.conflicts, scope)
	return nil
}

func seedHousehold(t *testing.T, db *store.SQLiteStore) {
	t.Helper()
	if err := db.PutAccount(domain.Account{ID: "acc-1", Name: "Checking", Class: domain.ClassAsset, Type: domain.AccountType("checking"), Currency: "USD"}); err != nil {
		t.Fatal(err)
	}
	if err := db.PutCategory(domain.Category{ID: "cat-1", Name: "Groceries", Kind: domain.CategoryKind("expense")}); err != nil {
		t.Fatal(err)
	}
	if err := db.PutTransaction(domain.Transaction{
		ID: "tx-1", AccountID: "acc-1", CategoryID: "cat-1",
		Date: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), Amount: money.New(-2500, "USD"), Payee: "Market", Desc: "Market",
	}); err != nil {
		t.Fatal(err)
	}
}

func captureDelta(t *testing.T, db *store.SQLiteStore, fn func()) []store.RecordChange {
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

func TestV2TwoDeviceAutoMergeLiveApplyWithoutConflict(t *testing.T) {
	srv := newMemBlobSyncServer()
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-default"}
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)

	localA := newSQLiteLocalAdapter(t)
	seedHousehold(t, localA.db)
	stateA := newMemStateStore()
	engA, err := New(Config{Scope: scope, DeviceID: "dev-a", Now: func() time.Time { return now }}, srv, &fakeCipher{}, localA, stateA)
	if err != nil {
		t.Fatal(err)
	}

	// Device A performs initial sync (seeds v2 log + compacted snapshot).
	if err := engA.SyncOnce(context.Background()); err != nil {
		t.Fatalf("device A initial sync: %v", err)
	}
	if engA.Status().Phase != syncstate.PhaseSynced || engA.Status().AppliedSeq != 1 {
		t.Fatalf("device A status = %+v", engA.Status())
	}

	// Device B bootstraps cleanly from v2 snapshot (live-apply, no reload).
	localB := newSQLiteLocalAdapter(t)
	stateB := newMemStateStore()
	engB, err := New(Config{Scope: scope, DeviceID: "dev-b", Now: func() time.Time { return now }}, srv, &fakeCipher{}, localB, stateB)
	if err != nil {
		t.Fatal(err)
	}
	if err := engB.SyncOnce(context.Background()); err != nil {
		t.Fatalf("device B bootstrap sync: %v", err)
	}
	if localB.snapshotCount != 1 {
		t.Fatalf("expected 1 bootstrap snapshot apply on B, got %d", localB.snapshotCount)
	}

	// Both devices edit DIFFERENT transactions offline (non-overlapping).
	changesA := captureDelta(t, localA.db, func() {
		_ = localA.db.PutTransaction(domain.Transaction{
			ID: "tx-a", AccountID: "acc-1", CategoryID: "cat-1",
			Date: now, Amount: money.New(-1500, "USD"), Payee: "Coffee A", Desc: "Coffee A",
		})
	})
	if err := engA.EnqueueRecords("chg-a-1", changesA); err != nil {
		t.Fatal(err)
	}

	changesB := captureDelta(t, localB.db, func() {
		_ = localB.db.PutTransaction(domain.Transaction{
			ID: "tx-b", AccountID: "acc-1", CategoryID: "cat-1",
			Date: now, Amount: money.New(-3200, "USD"), Payee: "Books B", Desc: "Books B",
		})
	})
	if err := engB.EnqueueRecords("chg-b-1", changesB); err != nil {
		t.Fatal(err)
	}

	// Device A pushes first, then Device B syncs — B must auto-merge A's tx-a
	// live in place and push tx-b with ZERO conflict!
	if err := engA.SyncOnce(context.Background()); err != nil {
		t.Fatalf("device A push: %v", err)
	}
	if err := engB.SyncOnce(context.Background()); err != nil {
		t.Fatalf("device B sync: %v", err)
	}
	if engB.Status().Phase != syncstate.PhaseSynced {
		t.Fatalf("device B phase = %q, want synced", engB.Status().Phase)
	}
	if localB.liveApplyCount != 1 {
		t.Fatalf("expected live incremental apply on B, got %d", localB.liveApplyCount)
	}

	// Device A pulls B's tx-b live in place.
	if err := engA.SyncOnce(context.Background()); err != nil {
		t.Fatalf("device A pull: %v", err)
	}
	for name, db := range map[string]*store.SQLiteStore{"A": localA.db, "B": localB.db} {
		txns, err := db.ListTransactions()
		if err != nil {
			t.Fatal(err)
		}
		if len(txns) != 3 {
			t.Fatalf("device %s txns = %d, want 3 (tx-1, tx-a, tx-b)", name, len(txns))
		}
	}
}

func TestV2TrueConflictCheckpointAndResolutions(t *testing.T) {
	modes := []string{"keep-local", "use-server", "merge-prefer-local", "merge-prefer-server", "merge-after-edit", "merge-after-delete"}
	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			srv := newMemBlobSyncServer()
			scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-1"}
			now := time.Date(2026, 11, 27, 13, 0, 0, 0, time.UTC)

			localA := newSQLiteLocalAdapter(t)
			seedHousehold(t, localA.db)
			engA, _ := New(Config{Scope: scope, DeviceID: "dev-a", Now: func() time.Time { return now }}, srv, &fakeCipher{}, localA, newMemStateStore())
			if err := engA.SyncOnce(context.Background()); err != nil {
				t.Fatal(err)
			}

			localB := newSQLiteLocalAdapter(t)
			stateB := newMemStateStore()
			engB, _ := New(Config{Scope: scope, DeviceID: "dev-b", Now: func() time.Time { return now }}, srv, &fakeCipher{}, localB, stateB)
			if err := engB.SyncOnce(context.Background()); err != nil {
				t.Fatal(err)
			}

			// Both A and B edit tx-1 offline (AND B also adds tx-b-only).
			changesA := captureDelta(t, localA.db, func() {
				_ = localA.db.PutTransaction(domain.Transaction{
					ID: "tx-1", AccountID: "acc-1", CategoryID: "cat-1",
					Date: now, Amount: money.New(-9900, "USD"), Payee: "Server Merchant A", Desc: "Server Merchant A",
				})
				_ = localA.db.PutTransaction(domain.Transaction{
					ID: "tx-a-only", AccountID: "acc-1", CategoryID: "cat-1",
					Date: now, Amount: money.New(-1100, "USD"), Payee: "Only On A", Desc: "Only On A",
				})
			})
			_ = engA.EnqueueRecords("chg-a-conflict", changesA)
			if err := engA.SyncOnce(context.Background()); err != nil {
				t.Fatal(err)
			}

			changesB := captureDelta(t, localB.db, func() {
				_ = localB.db.PutTransaction(domain.Transaction{
					ID: "tx-1", AccountID: "acc-1", CategoryID: "cat-1",
					Date: now, Amount: money.New(-5500, "USD"), Payee: "Local Merchant B", Desc: "Local Merchant B",
				})
				_ = localB.db.PutTransaction(domain.Transaction{
					ID: "tx-b-only", AccountID: "acc-1", CategoryID: "cat-1",
					Date: now, Amount: money.New(-2200, "USD"), Payee: "Only On B", Desc: "Only On B",
				})
			})
			_ = engB.EnqueueRecords("chg-b-conflict", changesB)

			// Syncing B MUST enter PhaseConflict and create a durable conflictcheckpoint.
			if err := engB.SyncOnce(context.Background()); err != nil {
				t.Fatalf("device B conflict sync err: %v", err)
			}
			if engB.Status().Phase != syncstate.PhaseConflict {
				t.Fatalf("phase = %q, want conflict", engB.Status().Phase)
			}
			// Routine offline notification must NOT overwrite conflict phase.
			engB.NotifyOffline()
			if engB.Status().Phase != syncstate.PhaseConflict {
				t.Fatalf("NotifyOffline clobbered conflict phase: %q", engB.Status().Phase)
			}
			engB.NotifyOnline()

			conflict, err := stateB.LoadConflict(scope)
			if err != nil || conflict == nil {
				t.Fatalf("expected stored conflict checkpoint, got %+v err=%v", conflict, err)
			}
			if len(conflict.CollidingKeys) != 1 || conflict.CollidingKeys[0].ID != "tx-1" {
				t.Fatalf("colliding keys = %+v, want [transactions/tx-1]", conflict.CollidingKeys)
			}
			// Verify deterministic conflictcheckpoint.Compare works on stored copies.
			localSnap, _, err := DatasetToCheckpointSnapshot(conflict.LocalJSON)
			if err != nil {
				t.Fatal(err)
			}
			serverSnap, _, err := DatasetToCheckpointSnapshot(conflict.ServerJSON)
			if err != nil {
				t.Fatal(err)
			}
			cmp, err := conflictcheckpoint.Compare(localSnap, serverSnap)
			if err != nil || !cmp.Available || len(cmp.Changes) == 0 {
				t.Fatalf("Compare failed: %+v err=%v", cmp, err)
			}

			switch mode {
			case "merge-after-edit", "merge-after-delete":
				later := captureDelta(t, localB.db, func() {
					if mode == "merge-after-delete" {
						if _, err := localB.db.DeleteTransaction("tx-b-only"); err != nil {
							t.Fatal(err)
						}
					} else if err := localB.db.PutTransaction(domain.Transaction{
						ID: "tx-1", AccountID: "acc-1", CategoryID: "cat-1", Date: now,
						Amount: money.New(-6600, "USD"), Payee: "Later local edit", Desc: "Later local edit",
					}); err != nil {
						t.Fatal(err)
					}
				})
				if err := engB.EnqueueRecords("chg-after-conflict", later); err != nil {
					t.Fatal(err)
				}
				before, _ := localB.ExportRedactedJSON()
				outboxBefore, _ := stateB.LoadOutbox()
				if _, err := engB.ResolveMerge(context.Background(), PreferLocal); !errors.Is(err, ErrConflictCopyOutdated) {
					t.Fatalf("merge error = %v, want outdated conflict", err)
				}
				after, _ := localB.ExportRedactedJSON()
				outboxAfter, _ := stateB.LoadOutbox()
				remaining, _ := stateB.LoadConflict(scope)
				if !bytes.Equal(before, after) || len(outboxAfter) != len(outboxBefore) || remaining == nil {
					t.Fatal("refused merge changed local data, outbox, or conflict")
				}
				return
			case "keep-local":
				// Edits made after the checkpoint must not be rolled back when
				// the user chooses to keep this device's data.
				later := captureDelta(t, localB.db, func() {
					if err := localB.db.PutTransaction(domain.Transaction{
						ID: "tx-1", AccountID: "acc-1", CategoryID: "cat-1",
						Date: now, Amount: money.New(-6600, "USD"), Payee: "Later local edit", Desc: "Later local edit",
					}); err != nil {
						t.Fatal(err)
					}
				})
				if err := engB.EnqueueRecords("chg-after-conflict", later); err != nil {
					t.Fatal(err)
				}
				if err := engB.ResolveKeepLocal(context.Background()); err != nil {
					t.Fatal(err)
				}
				tx1, ok, _ := localB.db.GetTransaction("tx-1")
				if !ok || tx1.Payee != "Later local edit" {
					t.Fatalf("keep-local tx-1 = %+v", tx1)
				}
			case "use-server":
				if err := engB.ResolveUseServer(context.Background()); err != nil {
					t.Fatal(err)
				}
				tx1, ok, _ := localB.db.GetTransaction("tx-1")
				if !ok || tx1.Payee != "Server Merchant A" {
					t.Fatalf("use-server tx-1 = %+v", tx1)
				}
			case "merge-prefer-local":
				if _, err := engB.ResolveMerge(context.Background(), PreferLocal); err != nil {
					t.Fatal(err)
				}
				tx1, _, _ := localB.db.GetTransaction("tx-1")
				_, hasA, _ := localB.db.GetTransaction("tx-a-only")
				_, hasB, _ := localB.db.GetTransaction("tx-b-only")
				if tx1.Payee != "Local Merchant B" || !hasA || !hasB {
					t.Fatalf("merge-prefer-local failed: tx1=%q hasA=%v hasB=%v", tx1.Payee, hasA, hasB)
				}
			case "merge-prefer-server":
				if _, err := engB.ResolveMerge(context.Background(), PreferServer); err != nil {
					t.Fatal(err)
				}
				tx1, _, _ := localB.db.GetTransaction("tx-1")
				_, hasA, _ := localB.db.GetTransaction("tx-a-only")
				_, hasB, _ := localB.db.GetTransaction("tx-b-only")
				if tx1.Payee != "Server Merchant A" || !hasA || !hasB {
					t.Fatalf("merge-prefer-server failed: tx1=%q hasA=%v hasB=%v", tx1.Payee, hasA, hasB)
				}
			}

			if engB.Status().Phase != syncstate.PhaseSynced {
				t.Fatalf("post-resolve phase = %q, want synced", engB.Status().Phase)
			}
			// Device A catches up to B's resolution cleanly!
			if err := engA.SyncOnce(context.Background()); err != nil {
				t.Fatalf("device A catch-up after resolution: %v", err)
			}
		})
	}
}

func TestV2IdempotentRetryAfterDroppedReplyNoFalseConflict(t *testing.T) {
	srv := newMemBlobSyncServer()
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-1"}
	local := newSQLiteLocalAdapter(t)
	seedHousehold(t, local.db)
	st := newMemStateStore()
	eng, _ := New(Config{Scope: scope, DeviceID: "dev-1"}, srv, &fakeCipher{}, local, st)

	if err := eng.SyncOnce(context.Background()); err != nil {
		t.Fatal(err)
	}

	changes := captureDelta(t, local.db, func() {
		_ = local.db.PutTransaction(domain.Transaction{
			ID: "tx-retry", AccountID: "acc-1", CategoryID: "cat-1",
			Date: time.Date(2026, 5, 14, 0, 0, 0, 0, time.UTC), Amount: money.New(-500, "USD"), Payee: "Retry Cafe", Desc: "Retry Cafe",
		})
	})
	_ = eng.EnqueueRecords("stable-change-id", changes)

	// Server commits the append, then drops the WebSocket before reply arrives!
	srv.dropReply = true
	if err := eng.SyncOnce(context.Background()); err == nil {
		t.Fatal("expected error when reply was dropped")
	}
	if eng.Status().Phase != syncstate.PhaseError || eng.NextRetryDelay() <= 0 {
		t.Fatalf("expected error phase + positive retry delay, got %+v delay=%v", eng.Status(), eng.NextRetryDelay())
	}

	// Retry MUST succeed idempotently with ZERO false conflict and exact same seq!
	if err := eng.SyncOnce(context.Background()); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	if eng.Status().Phase != syncstate.PhaseSynced {
		t.Fatalf("retry phase = %q, want synced", eng.Status().Phase)
	}
	if srv.head["ws-1"] != 2 {
		t.Fatalf("server head = %d, want 2 (idempotent dedup)", srv.head["ws-1"])
	}
}

func TestV2LogTruncationBootstrapsFromSnapshot(t *testing.T) {
	srv := newMemBlobSyncServer()
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-1"}
	localA := newSQLiteLocalAdapter(t)
	seedHousehold(t, localA.db)
	engA, _ := New(Config{Scope: scope, DeviceID: "dev-a", SnapshotInterval: 2}, srv, &fakeCipher{}, localA, newMemStateStore())
	if err := engA.SyncOnce(context.Background()); err != nil {
		t.Fatal(err)
	}

	localB := newSQLiteLocalAdapter(t)
	engB, _ := New(Config{Scope: scope, DeviceID: "dev-b"}, srv, &fakeCipher{}, localB, newMemStateStore())
	if err := engB.SyncOnce(context.Background()); err != nil {
		t.Fatal(err)
	}

	// Device A makes 3 edits so a compacted snapshot is uploaded, then server
	// prunes older log entries before seq 3.
	for i := 1; i <= 3; i++ {
		delta := captureDelta(t, localA.db, func() {
			_ = localA.db.PutTransaction(domain.Transaction{
				ID: fmt.Sprintf("tx-p-%d", i), AccountID: "acc-1", CategoryID: "cat-1",
				Date: time.Date(2026, 5, 14, 0, 0, 0, 0, time.UTC), Amount: money.New(int64(-100*i), "USD"), Payee: fmt.Sprintf("Shop %d", i), Desc: fmt.Sprintf("Shop %d", i),
			})
		})
		_ = engA.EnqueueRecords(fmt.Sprintf("chg-p-%d", i), delta)
		if err := engA.SyncOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	srv.pruneBefore("ws-1", 3)

	// Device B is still at seq 1 -> DetectLogTruncation must detect the gap and
	// seamlessly bootstrap from the compacted snapshot + tail!
	if err := engB.SyncOnce(context.Background()); err != nil {
		t.Fatalf("device B truncated catch-up failed: %v", err)
	}
	for i := 1; i <= 3; i++ {
		if _, ok, _ := localB.db.GetTransaction(fmt.Sprintf("tx-p-%d", i)); !ok {
			t.Fatalf("missing tx-p-%d after truncated snapshot catch-up", i)
		}
	}
}

func TestV2OutboxNeverOverwritesNewerEditOnFailure(t *testing.T) {
	scope := conflictcheckpoint.Scope{ServerID: "s", AccountID: "a", WorkspaceID: "w"}
	outbox := []OutboxEntry{
		{ChangeID: "h1", ServerID: "s", AccountID: "a", WorkspaceID: "w", Kind: BatchKindRecords, Changes: []store.RecordChange{{Table: "transactions", ID: "1", After: []byte(`{"id":"1"}`)}}},
	}
	// Concurrent local edit arrives while h1 is in flight.
	outbox = EnqueueOutbox(outbox, OutboxEntry{
		ChangeID: "h2", ServerID: "s", AccountID: "a", WorkspaceID: "w", Kind: BatchKindRecords, Changes: []store.RecordChange{{Table: "transactions", ID: "2", After: []byte(`{"id":"2"}`)}},
	})
	// h1 fails -> MarkOutboxAttempt must keep h2 intact!
	outbox = MarkOutboxAttempt(outbox, map[string]bool{"h1": true}, "timeout")
	if len(outbox) != 2 || outbox[0].Attempts != 1 || outbox[1].ChangeID != "h2" || outbox[1].Attempts != 0 {
		t.Fatalf("outbox corrupted after h1 failure: %+v", outbox)
	}
	// h1 succeeds later -> RemoveOutboxByIDs leaves h2 intact!
	outbox = RemoveOutboxByIDs(outbox, map[string]bool{"h1": true})
	if len(outbox) != 1 || outbox[0].ChangeID != "h2" {
		t.Fatalf("outbox corrupted after h1 ack: %+v", outbox)
	}
	_ = scope
}

func TestDetectLogTruncation(t *testing.T) {
	cases := []struct {
		name    string
		since   int64
		head    int64
		changes []backendrpc.BlobChange
		want    bool
	}{
		{"caught up", 5, 5, nil, false},
		{"contiguous next", 5, 7, []backendrpc.BlobChange{{Seq: 6}, {Seq: 7}}, false},
		{"gap after since", 2, 7, []backendrpc.BlobChange{{Seq: 5}, {Seq: 6}}, true},
		{"empty page while behind head", 2, 7, nil, true},
		{"fresh device contiguous from 1", 0, 2, []backendrpc.BlobChange{{Seq: 1}, {Seq: 2}}, false},
		{"fresh device seq 1 pruned", 0, 5, []backendrpc.BlobChange{{Seq: 3}}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := DetectLogTruncation(tc.since, tc.head, tc.changes); got != tc.want {
				t.Fatalf("DetectLogTruncation(%d, %d, %v) = %v, want %v", tc.since, tc.head, tc.changes, got, tc.want)
			}
		})
	}
}
