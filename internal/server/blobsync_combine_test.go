// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/syncstate"
)

type combineDevice struct {
	engine *syncengine.Engine
	db     *store.SQLiteStore
	local  *localSQLiteDataset
	state  *memEngineState
}

func newCombineDevice(t *testing.T, svc *BlobSyncService, scope conflictcheckpoint.Scope, deviceID string, now time.Time) *combineDevice {
	t.Helper()
	db, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	local := &localSQLiteDataset{db: db}
	st := newMemEngineState()
	cfg := syncengine.Config{
		Scope:           scope,
		DeviceID:        deviceID,
		Now:             func() time.Time { return now },
		HasLocalDataset: func() bool { return true },
	}
	eng, err := syncengine.New(cfg, &liveBlobSyncTransport{svc: svc}, noopCipher{}, local, st)
	if err != nil {
		t.Fatal(err)
	}
	return &combineDevice{engine: eng, db: db, local: local, state: st}
}

func seedCombineBase(t *testing.T, db *store.SQLiteStore, now time.Time) {
	t.Helper()
	if err := db.PutAccount(domain.Account{
		ID: "acc-1", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OpeningBalance: money.New(100000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.PutCategory(domain.Category{ID: "cat-1", Name: "Groceries", Kind: domain.CategoryKind("expense")}); err != nil {
		t.Fatal(err)
	}
	if err := db.PutTransaction(domain.Transaction{
		ID: "tx-base", AccountID: "acc-1", CategoryID: "cat-1",
		Date: now, Amount: money.New(-1500, "USD"), Payee: "Base", Desc: "Base",
	}); err != nil {
		t.Fatal(err)
	}
}

func (d *combineDevice) putTx(t *testing.T, changeID, txID, payee string, cents int64, now time.Time) {
	t.Helper()
	delta := recordDelta(t, d.db, func() {
		if err := d.db.PutTransaction(domain.Transaction{
			ID: txID, AccountID: "acc-1", CategoryID: "cat-1",
			Date: now, Amount: money.New(cents, "USD"), Payee: payee, Desc: payee,
		}); err != nil {
			t.Fatal(err)
		}
	})
	if err := d.engine.EnqueueRecords(changeID, delta); err != nil {
		t.Fatal(err)
	}
}

func (d *combineDevice) txPayees(t *testing.T) map[string]string {
	t.Helper()
	rows, err := d.db.ListTransactions()
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r.ID] = r.Payee
	}
	return out
}

func (d *combineDevice) syncOK(t *testing.T, ctx context.Context, label string) {
	t.Helper()
	if err := d.engine.SyncOnce(ctx); err != nil {
		t.Fatalf("%s: %v", label, err)
	}
	if got := d.engine.Status().Phase; got != syncstate.PhaseSynced {
		t.Fatalf("%s: phase=%q (%s), want synced", label, got, d.engine.Status().Message)
	}
}

type flakyAppendTransport struct {
	syncengine.Transport
	failBefore int
	dropAfter  int
}

func (f *flakyAppendTransport) AppendChanges(ctx context.Context, req backendrpc.AppendChangesRequest) (backendrpc.AppendChangesResponse, error) {
	if f.failBefore > 0 {
		f.failBefore--
		return backendrpc.AppendChangesResponse{}, errors.New("temporary append failure")
	}
	resp, err := f.Transport.AppendChanges(ctx, req)
	if err == nil && f.dropAfter > 0 {
		f.dropAfter--
		return backendrpc.AppendChangesResponse{}, errors.New("dropped append reply")
	}
	return resp, err
}

func openCombineTestServer(t *testing.T) (*BlobSyncService, context.Context) {
	t.Helper()
	srvStore, err := OpenStore(filepath.Join(t.TempDir(), "combine.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srvStore.Close() })
	return NewBlobSyncService(srvStore, Config{}), blobSyncContext("u")
}

// TestBlobSyncCombineMultiDeviceScenarios exercises the current app's combine policy
// (PreserveConflict nil) against the real repository BlobSyncService.
func TestBlobSyncCombineMultiDeviceScenarios(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

	for _, order := range []string{"A-then-B", "B-then-A"} {
		t.Run("offline edits multiple rounds "+order, func(t *testing.T) {
			svc, ctx := openCombineTestServer(t)
			scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "u", WorkspaceID: "ws-" + order}
			devA := newCombineDevice(t, svc, scope, "dev-a", now)
			devB := newCombineDevice(t, svc, scope, "dev-b", now)

			seedCombineBase(t, devA.db, now)
			devA.syncOK(t, ctx, "A seed")
			devB.syncOK(t, ctx, "B join")

			for round := 1; round <= 3; round++ {
				suffix := string(rune('0' + round))
				devA.putTx(t, "a-r"+suffix, "tx-a-"+suffix, "A"+suffix, -1000*int64(round), now)
				devB.putTx(t, "b-r"+suffix, "tx-b-"+suffix, "B"+suffix, -2000*int64(round), now)
				if order == "A-then-B" {
					devA.syncOK(t, ctx, "A push round "+suffix)
					devB.syncOK(t, ctx, "B merge round "+suffix)
					devA.syncOK(t, ctx, "A pull round "+suffix)
				} else {
					devB.syncOK(t, ctx, "B push round "+suffix)
					devA.syncOK(t, ctx, "A merge round "+suffix)
					devB.syncOK(t, ctx, "B pull round "+suffix)
				}
			}

			want := map[string]string{
				"tx-base": "Base",
				"tx-a-1":  "A1", "tx-b-1": "B1",
				"tx-a-2": "A2", "tx-b-2": "B2",
				"tx-a-3": "A3", "tx-b-3": "B3",
			}
			for name, d := range map[string]*combineDevice{"A": devA, "B": devB} {
				if c, _ := d.state.LoadConflict(scope); c != nil {
					t.Fatalf("%s raised unexpected conflict: %+v", name, c.CollidingKeys)
				}
				got := d.txPayees(t)
				if len(got) != len(want) {
					t.Fatalf("%s tx count=%d (%v), want %v", name, len(got), got, want)
				}
				for id, payee := range want {
					if got[id] != payee {
						t.Errorf("%s[%s]=%q, want %q", name, id, got[id], payee)
					}
				}
			}
		})
	}

	t.Run("same record contradiction pauses and converges without loop", func(t *testing.T) {
		svc, ctx := openCombineTestServer(t)
		scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "u", WorkspaceID: "ws-collide"}
		devA := newCombineDevice(t, svc, scope, "dev-a", now)
		devB := newCombineDevice(t, svc, scope, "dev-b", now)

		seedCombineBase(t, devA.db, now)
		devA.syncOK(t, ctx, "A seed")
		devB.syncOK(t, ctx, "B join")

		devA.putTx(t, "a-edit", "tx-base", "From A", -3000, now)
		devB.putTx(t, "b-edit", "tx-base", "From B", -4000, now)
		devA.syncOK(t, ctx, "A push")

		if err := devB.engine.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if devB.engine.Status().Phase != syncstate.PhaseConflict {
			t.Fatalf("B phase=%q, want conflict", devB.engine.Status().Phase)
		}
		conflict, err := devB.state.LoadConflict(scope)
		if err != nil || conflict == nil || len(conflict.CollidingKeys) != 1 {
			t.Fatalf("conflict=%+v err=%v, want 1 colliding key", conflict, err)
		}
		// User chooses B's version explicitly.
		if _, err := devB.engine.ResolveMerge(ctx, syncengine.PreferLocal); err != nil {
			t.Fatalf("ResolveMerge: %v", err)
		}
		devA.syncOK(t, ctx, "A accept merged copy")
		headAfter := devA.engine.Status().AppliedSeq
		for range 3 {
			devA.syncOK(t, ctx, "A idle")
			devB.syncOK(t, ctx, "B idle")
		}
		if devA.engine.Status().AppliedSeq != headAfter || devB.engine.Status().AppliedSeq != headAfter {
			t.Fatalf("republish loop detected: head=%d A=%d B=%d", headAfter, devA.engine.Status().AppliedSeq, devB.engine.Status().AppliedSeq)
		}
		if got := devA.txPayees(t)["tx-base"]; got != "From B" {
			t.Fatalf("A tx-base=%q, want From B", got)
		}
		if got := devB.txPayees(t)["tx-base"]; got != "From B" {
			t.Fatalf("B tx-base=%q, want From B", got)
		}
	})

	t.Run("device with old whole copy preserves both sides", func(t *testing.T) {
		svc, ctx := openCombineTestServer(t)
		scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "u", WorkspaceID: "ws-old-copy"}
		devA := newCombineDevice(t, svc, scope, "dev-a", now)
		devB := newCombineDevice(t, svc, scope, "dev-b", now)

		seedCombineBase(t, devA.db, now)
		devA.putTx(t, "a-1", "tx-a-only", "Server Side", -1200, now)
		devA.syncOK(t, ctx, "A seed")

		// Device B has an old whole copy staged at AppliedSeq == 0.
		seedCombineBase(t, devB.db, now)
		if err := devB.db.PutTransaction(domain.Transaction{
			ID: "tx-b-old", AccountID: "acc-1", CategoryID: "cat-1",
			Date: now, Amount: money.New(-2200, "USD"), Payee: "Old Device", Desc: "Old Device",
		}); err != nil {
			t.Fatal(err)
		}
		rawB, err := devB.local.ExportRedactedJSON()
		if err != nil {
			t.Fatal(err)
		}
		if err := devB.engine.EnqueueSnapshot("b-old-snap", rawB); err != nil {
			t.Fatal(err)
		}
		if err := devB.engine.SyncOnce(ctx); err != nil {
			t.Fatalf("B sync with old whole copy: %v", err)
		}
		if devB.engine.Status().Phase != syncstate.PhaseConflict {
			t.Fatalf("B phase=%q, want conflict", devB.engine.Status().Phase)
		}
		if _, err := devB.engine.ResolveMerge(ctx, syncengine.PreferLocal); err != nil {
			t.Fatalf("B ResolveMerge: %v", err)
		}
		devA.syncOK(t, ctx, "A pull merged")
		for name, d := range map[string]*combineDevice{"A": devA, "B": devB} {
			got := d.txPayees(t)
			if got["tx-a-only"] != "Server Side" || got["tx-b-old"] != "Old Device" {
				t.Fatalf("%s missing records after old-copy merge: %v", name, got)
			}
		}
	})

	t.Run("failure halfway recovers without losing or duplicating changes", func(t *testing.T) {
		svc, ctx := openCombineTestServer(t)
		scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "u", WorkspaceID: "ws-halfway"}
		devA := newCombineDevice(t, svc, scope, "dev-a", now)
		devB := newCombineDevice(t, svc, scope, "dev-b", now)

		seedCombineBase(t, devA.db, now)
		devA.syncOK(t, ctx, "A seed")
		devB.syncOK(t, ctx, "B join")

		devA.putTx(t, "a-flaky", "tx-a-flaky", "Survived Failure", -5500, now)
		devB.putTx(t, "b-clean", "tx-b-clean", "Other Device", -6600, now)

		// Rebuild A's engine with a transport that fails once before commit and drops one reply after commit.
		flaky := &flakyAppendTransport{Transport: &liveBlobSyncTransport{svc: svc}, failBefore: 1, dropAfter: 1}
		engA, err := syncengine.New(syncengine.Config{
			Scope:    scope,
			DeviceID: "dev-a",
			Now:      func() time.Time { return now },
		}, flaky, noopCipher{}, devA.local, devA.state)
		if err != nil {
			t.Fatal(err)
		}
		devA.engine = engA

		if err := devA.engine.SyncOnce(ctx); err == nil {
			t.Fatal("expected first flaky append failure")
		}
		if err := devA.engine.SyncOnce(ctx); err == nil {
			t.Fatal("expected second dropped reply failure")
		}
		// B merges while A still thinks its reply was lost.
		devB.syncOK(t, ctx, "B merges A's committed edit with B's")
		// A retries and acknowledges its own already-committed change idempotently.
		devA.syncOK(t, ctx, "A retries after dropped reply")

		for name, d := range map[string]*combineDevice{"A": devA, "B": devB} {
			got := d.txPayees(t)
			if got["tx-a-flaky"] != "Survived Failure" || got["tx-b-clean"] != "Other Device" {
				t.Fatalf("%s missing edit after halfway failure: %v", name, got)
			}
		}
	})

	t.Run("older app version on other side keeps both sides on concurrent edit", func(t *testing.T) {
		svc, ctx := openCombineTestServer(t)
		scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "u", WorkspaceID: "ws-older"}
		devNew := newCombineDevice(t, svc, scope, "dev-new", now)

		// Older device starts bare (hadLocalDataset == false) until it joins the server.
		oldHasLocal := false
		oldDB, err := store.NewMemory()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = oldDB.Close() })
		oldLocal, oldState := &localSQLiteDataset{db: oldDB}, newMemEngineState()
		oldEng, err := syncengine.New(syncengine.Config{
			Scope:            scope,
			DeviceID:         "dev-old",
			Now:              func() time.Time { return now },
			HasLocalDataset:  func() bool { return oldHasLocal },
			PreserveConflict: func(context.Context, syncengine.StoredConflict, []byte) error { return nil },
		}, &liveBlobSyncTransport{svc: svc}, noopCipher{}, oldLocal, oldState)
		if err != nil {
			t.Fatal(err)
		}
		devOld := &combineDevice{engine: oldEng, db: oldDB, local: oldLocal, state: oldState}

		seedCombineBase(t, devNew.db, now)
		devNew.syncOK(t, ctx, "new seed")
		devOld.syncOK(t, ctx, "old join")
		oldHasLocal = true

		// Case 1: concurrent unpushed edit on the new app when the older app republishes a whole copy.
		// devNew pushes tx-trigger so devOld hits its legacy PreserveConflict path and republishes a
		// BatchKindSnapshot containing tx-old; devNew then edits tx-new offline and syncs.
		devNew.putTx(t, "new-trig", "tx-trigger", "Trigger", -500, now)
		devNew.syncOK(t, ctx, "new pushes trigger")
		devNew.putTx(t, "new-1", "tx-new", "New App", -1100, now)
		devOld.putTx(t, "old-1", "tx-old", "Old App", -2100, now)
		devOld.syncOK(t, ctx, "old client-first republish")
		if err := devNew.engine.SyncOnce(ctx); err != nil {
			t.Fatalf("new sync with pending edit against older snapshot: %v", err)
		}
		if devNew.engine.Status().Phase != syncstate.PhaseConflict {
			t.Fatalf("new phase=%q, want conflict against older whole-copy republish", devNew.engine.Status().Phase)
		}
		if _, err := devNew.engine.ResolveMerge(ctx, syncengine.PreferLocal); err != nil {
			t.Fatalf("new ResolveMerge: %v", err)
		}
		got := devNew.txPayees(t)
		if got["tx-new"] != "New App" || got["tx-old"] != "Old App" {
			t.Fatalf("new device lost edits after merging older app snapshot: %v", got)
		}

		// Case 2: once the new app has already pushed and its outbox is empty, an older app
		// running PreserveConflict still republishes a whole-copy snapshot that lacks the new
		// edit, and a clean client accepts that snapshot (rollout note: update all devices).
		if err := devOld.engine.SyncOnce(ctx); err != nil {
			t.Fatalf("old sync before use-server: %v", err)
		}
		if err := devOld.engine.ResolveUseServer(ctx); err != nil {
			t.Fatalf("old ResolveUseServer: %v", err)
		}
		devNew.putTx(t, "new-2", "tx-new-pushed", "Already Pushed", -3100, now)
		devOld.putTx(t, "old-2", "tx-old-overwrite", "Older Whole Copy", -4100, now)
		devNew.syncOK(t, ctx, "new pushes tx-new-pushed")
		devOld.syncOK(t, ctx, "old client-first republishes stale whole copy")
		devNew.syncOK(t, ctx, "clean new client accepts older snapshot")
		gotAfter := devNew.txPayees(t)
		if gotAfter["tx-old-overwrite"] != "Older Whole Copy" {
			t.Fatalf("clean new client missing older snapshot tx: %v", gotAfter)
		}
		if gotAfter["tx-new-pushed"] != "" {
			t.Fatalf("expected clean client to reflect older whole-copy snapshot, got %v", gotAfter)
		}
	})
}
