// SPDX-License-Identifier: MIT

package syncengine

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestFetchRemoteAndSampleGuard(t *testing.T) {
	ctx := t.Context()
	scope := conflictcheckpoint.Scope{ServerID: "srv", AccountID: "acc", WorkspaceID: "ws"}

	t.Run("empty server returns nil without reading or seeding local", func(t *testing.T) {
		server := newMemBlobSyncServer()
		local := newSQLiteLocalAdapter(t)
		if err := local.db.PutAccount(domain.Account{
			ID: "sample-acc", Name: "Sample Secret", OwnerID: domain.GroupOwnerID,
			Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking,
			OpeningBalance: money.New(99900, "USD"),
		}); err != nil {
			t.Fatal(err)
		}
		state := newMemStateStore()
		eng, err := New(Config{
			Scope:    scope,
			DeviceID: "dev-sample",
			IsSample: func() bool { return true },
		}, server, &fakeCipher{}, local, state)
		if err != nil {
			t.Fatal(err)
		}

		got, head, snapSeq, err := eng.FetchRemote(ctx)
		if err != nil {
			t.Fatalf("FetchRemote: %v", err)
		}
		if len(got) != 0 || head != 0 || snapSeq != 0 {
			t.Fatalf("FetchRemote empty = (%d bytes, head=%d, snap=%d), want (0, 0, 0)", len(got), head, snapSeq)
		}
		if server.head[scope.WorkspaceID] != 0 {
			t.Fatalf("server head = %d, want 0", server.head[scope.WorkspaceID])
		}

		// SyncOnce while IsSample is true must never seed the sample into the empty server.
		if err := eng.SyncOnce(ctx); err != nil {
			t.Fatalf("SyncOnce while sample: %v", err)
		}
		if server.head[scope.WorkspaceID] != 0 {
			t.Fatalf("SyncOnce seeded sample to server: head = %d", server.head[scope.WorkspaceID])
		}
		if outbox, _ := state.LoadOutbox(); len(outbox) != 0 {
			t.Fatalf("SyncOnce queued sample in outbox: %d entries", len(outbox))
		}
	})

	t.Run("changes-only server without snapshot never mixes local sample records", func(t *testing.T) {
		server := newMemBlobSyncServer()
		deviceA := newSQLiteLocalAdapter(t)
		if err := deviceA.db.PutAccount(domain.Account{
			ID: "real-acc", Name: "Real Checking", OwnerID: domain.GroupOwnerID,
			Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking,
			OpeningBalance: money.New(50000, "USD"),
		}); err != nil {
			t.Fatal(err)
		}
		_, ch, err := deviceA.db.ChangesSince(0)
		if err != nil {
			t.Fatal(err)
		}
		stateA := newMemStateStore()
		engA, err := New(Config{
			Scope:            scope,
			DeviceID:         "dev-a",
			SnapshotInterval: 100,
		}, server, &fakeCipher{}, deviceA, stateA)
		if err != nil {
			t.Fatal(err)
		}
		if err := engA.EnqueueRecords("chg-1", ch); err != nil {
			t.Fatal(err)
		}
		// Push only the record batch without uploading a snapshot by forcing SnapshotInterval high.
		cursorA, _ := stateA.LoadCursor(scope)
		if _, err := engA.pushOutboxLocked(ctx, &cursorA); err != nil {
			t.Fatalf("pushOutboxLocked: %v", err)
		}
		if server.head[scope.WorkspaceID] == 0 {
			t.Fatal("expected changes on server")
		}
		if _, hasSnap := server.snapshots[scope.WorkspaceID]; hasSnap {
			t.Fatal("test requires no snapshot on server")
		}

		// Device B holds sample records that must never appear in FetchRemote's result.
		deviceB := newSQLiteLocalAdapter(t)
		if err := deviceB.db.PutAccount(domain.Account{
			ID: "sample-acc", Name: "Sample Secret", OwnerID: domain.GroupOwnerID,
			Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking,
			OpeningBalance: money.New(12345, "USD"),
		}); err != nil {
			t.Fatal(err)
		}
		engB, err := New(Config{Scope: scope, DeviceID: "dev-b", IsSample: func() bool { return true }}, server, &fakeCipher{}, deviceB, newMemStateStore())
		if err != nil {
			t.Fatal(err)
		}
		raw, head, snapSeq, err := engB.FetchRemote(ctx)
		if err != nil {
			t.Fatalf("FetchRemote: %v", err)
		}
		if head != server.head[scope.WorkspaceID] || snapSeq != 0 {
			t.Fatalf("FetchRemote meta = (head=%d, snap=%d), want (head=%d, snap=0)", head, snapSeq, server.head[scope.WorkspaceID])
		}
		ds, err := store.Import(raw)
		if err != nil {
			t.Fatalf("store.Import: %v", err)
		}
		if len(ds.Accounts) != 1 || ds.Accounts[0].ID != "real-acc" {
			t.Fatalf("FetchRemote accounts = %+v, want only real-acc", ds.Accounts)
		}
	})
}
