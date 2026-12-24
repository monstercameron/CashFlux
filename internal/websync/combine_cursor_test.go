// SPDX-License-Identifier: MIT

package websync_test

import (
	"errors"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/websync"
)

func accountIDsAndBalances(app *appstate.App) map[string]int64 {
	out := make(map[string]int64)
	for _, a := range app.Accounts() {
		out[a.ID] = a.OpeningBalance.Amount
	}
	return out
}

func datasetAccountBalances(t *testing.T, data []byte) map[string]int64 {
	t.Helper()
	ds, err := store.Import(data)
	if err != nil {
		t.Fatalf("store.Import copy: %v", err)
	}
	out := make(map[string]int64, len(ds.Accounts))
	for _, a := range ds.Accounts {
		out[a.ID] = a.OpeningBalance.Amount
	}
	return out
}

// Point 1: Resolve saves BOTH this device's household (CopyConflict) and the server's copy
// (CopyServer) via real device.Device.KeepSyncCopies with distinct verified contents, restores
// cleanly via GoBack, and refuses without side effects when Copies is nil.
func TestCombineRealDeviceCopiesHoldBothSidesAndRestore(t *testing.T) {
	ctx := t.Context()

	r1 := newEdgeRig(t, nil, 10000, "dev-p1a")
	if err := r1.app.PutAccount(edgeAccount("acc-d1", "Device 1 Savings", 44400)); err != nil {
		t.Fatal(err)
	}
	r1.startSync(t, "")
	wsID := r1.srv.onlyWorkspaceID(t)

	// Device 2 uses a REAL *device.Device as Options.Copies.
	app2, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := app2.PutAccount(edgeAccount("acc-1", "Checking", 25000)); err != nil {
		t.Fatal(err)
	}
	if err := app2.PutAccount(edgeAccount("acc-d2", "Device 2 Travel", 77700)); err != nil {
		t.Fatal(err)
	}
	drawer2 := newEdgeDrawer()
	dev2 := device.New(app2, device.Options{Drawer: drawer2})
	tab2 := newEdgeTab(r1.srv)
	lck2 := &edgeLock{on: true, passcode: "secret-pass"}
	now := time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC)
	seq := 0
	sync2 := websync.New(websync.Options{
		App:         app2,
		Tab:         tab2,
		Drawer:      drawer2,
		Lock:        lck2,
		Cipher:      edgeCipher{},
		Copies:      dev2,
		AllowUpload: true,
		DeviceID:    "dev-p1b",
		After:       func(time.Duration, func()) {},
		Now:         func() time.Time { return now },
		NewID:       func() string { seq++; return fmt.Sprintf("p1b-%d", seq) },
	})
	t.Cleanup(sync2.Close)

	if err := sync2.FindServer(ctx, "https://sync.example"); err != nil {
		t.Fatalf("FindServer: %v", err)
	}
	if err := sync2.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"}); err != nil {
		t.Fatalf("SignIn: %v", err)
	}
	if err := sync2.Unlock(ctx, "secret-pass"); err != nil {
		t.Fatalf("Unlock: %v", err)
	}
	if err := sync2.StartSync(ctx, wsID); err != nil {
		t.Fatalf("StartSync: %v", err)
	}

	conflict, err := sync2.Conflict(ctx)
	if err != nil || conflict.ID == "" {
		t.Fatalf("expected conflict on device 2, got (%+v, %v)", conflict, err)
	}

	if err := sync2.Resolve(ctx, conflict.ID, settings.ResolveServer); err != nil {
		t.Fatalf("Resolve(ResolveServer): %v", err)
	}

	// Device 2 now holds Device 1's server household.
	after := accountIDsAndBalances(app2)
	if after["acc-1"] != 10000 || after["acc-d1"] != 44400 || len(after) != 2 {
		t.Fatalf("device 2 accounts after ResolveServer = %v, want acc-1=10000 acc-d1=44400", after)
	}

	// Real device.Device kept BOTH copies with distinct contents matching each side.
	safety, err := dev2.Safety(ctx)
	if err != nil {
		t.Fatalf("dev2.Safety: %v", err)
	}
	var localCopyID, serverCopyID string
	for _, cp := range safety.Copies {
		switch cp.Why {
		case settings.CopyConflict:
			localCopyID = cp.ID
		case settings.CopyServer:
			serverCopyID = cp.ID
		}
	}
	if localCopyID == "" || serverCopyID == "" {
		t.Fatalf("missing conflict copies on device: %+v", safety.Copies)
	}

	localFile, err := dev2.CopyFile(ctx, localCopyID)
	if err != nil {
		t.Fatalf("CopyFile(local): %v", err)
	}
	localBal := datasetAccountBalances(t, localFile.Data)
	if localBal["acc-1"] != 25000 || localBal["acc-d2"] != 77700 || len(localBal) != 2 {
		t.Fatalf("CopyConflict contents = %v, want device 2 local (acc-1=25000, acc-d2=77700)", localBal)
	}

	serverFile, err := dev2.CopyFile(ctx, serverCopyID)
	if err != nil {
		t.Fatalf("CopyFile(server): %v", err)
	}
	serverBal := datasetAccountBalances(t, serverFile.Data)
	if serverBal["acc-1"] != 10000 || serverBal["acc-d1"] != 44400 || len(serverBal) != 2 {
		t.Fatalf("CopyServer contents = %v, want device 1 server (acc-1=10000, acc-d1=44400)", serverBal)
	}

	// GoBack to CopyConflict actually restores Device 2's exact pre-resolution local household.
	if _, err := dev2.GoBack(ctx, localCopyID); err != nil {
		t.Fatalf("GoBack(localCopyID): %v", err)
	}
	restored := accountIDsAndBalances(app2)
	if restored["acc-1"] != 25000 || restored["acc-d2"] != 77700 || len(restored) != 2 {
		t.Fatalf("after GoBack(CopyConflict) = %v, want acc-1=25000 acc-d2=77700", restored)
	}
}

func TestCombineRefusesWhenCopiesStoreIsNil(t *testing.T) {
	ctx := t.Context()

	r1 := newEdgeRig(t, nil, 10000, "dev-nc1")
	r1.startSync(t, "")
	wsID := r1.srv.onlyWorkspaceID(t)

	app2, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := app2.PutAccount(edgeAccount("acc-1", "Checking", 33300)); err != nil {
		t.Fatal(err)
	}
	drawer2 := newEdgeDrawer()
	sync2 := websync.New(websync.Options{
		App:         app2,
		Tab:         newEdgeTab(r1.srv),
		Drawer:      drawer2,
		Lock:        &edgeLock{on: true, passcode: "secret-pass"},
		Cipher:      edgeCipher{},
		Copies:      nil, // explicitly unavailable
		AllowUpload: true,
		DeviceID:    "dev-nc2",
		After:       func(time.Duration, func()) {},
	})
	t.Cleanup(sync2.Close)

	_ = sync2.FindServer(ctx, "https://sync.example")
	_ = sync2.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"})
	_ = sync2.Unlock(ctx, "secret-pass")
	if err := sync2.StartSync(ctx, wsID); err != nil {
		t.Fatalf("StartSync: %v", err)
	}
	conflict, err := sync2.Conflict(ctx)
	if err != nil || conflict.ID == "" {
		t.Fatalf("expected conflict, got (%+v, %v)", conflict, err)
	}

	waitFor(t, "both initial watches refused", func() bool { return r1.srv.methodCount(backendrpc.MethodBlobSyncWatch) >= 2 })
	r1.srv.resetCalls()
	if err := sync2.Resolve(ctx, conflict.ID, settings.ResolveCombine); err == nil {
		t.Fatal("Resolve succeeded with nil Copies store")
	}
	if still, _ := sync2.Conflict(ctx); still.ID != conflict.ID {
		t.Fatalf("conflict lost after nil Copies refusal: %+v", still)
	}
	if r1.srv.callCount() != 0 {
		t.Fatalf("nil Copies refusal still contacted server: %v", r1.srv.callsSnapshot())
	}
	if got := accountIDsAndBalances(app2); got["acc-1"] != 33300 {
		t.Fatalf("local data modified after nil Copies refusal: %v", got)
	}
}

// Point 2: Combining disjoint edits from two devices never loses either side, and overlapping
// edits pause in SyncConflict (never auto-overwriting) while ResolveCombine preserves both
// sides' disjoint additions.
func TestCombineDisjointAndOverlappingEditsNeverLoseEitherSide(t *testing.T) {
	ctx := t.Context()

	t.Run("disjoint edits on two devices combine cleanly", func(t *testing.T) {
		r1 := newEdgeRig(t, nil, 10000, "dev-dj1")
		r1.startSync(t, "")
		wsID := r1.srv.onlyWorkspaceID(t)

		// Device 2 starts bare and syncs initial state.
		r2 := newEdgeRig(t, r1.srv, -1, "dev-dj2")
		r2.startSync(t, wsID)

		// Device 1 adds acc-d1 + tx-d1 and pushes.
		if err := r1.app.PutAccount(edgeAccount("acc-d1", "Emergency Fund", 30000)); err != nil {
			t.Fatal(err)
		}
		if err := r1.app.PutTransaction(domain.Transaction{
			ID: "tx-d1", AccountID: "acc-1", Desc: "Groceries", Date: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Amount: money.New(-4500, "USD"),
		}); err != nil {
			t.Fatal(err)
		}
		r1.syncer.Committed(ctx, kernel.Receipt{Command: "transactions.add"})
		if err := r1.api.SyncNow(ctx); err != nil {
			t.Fatalf("r1 SyncNow: %v", err)
		}

		// Device 2 adds disjoint acc-d2 + tx-d2 before pulling.
		if err := r2.app.PutAccount(edgeAccount("acc-d2", "Vacation", 50000)); err != nil {
			t.Fatal(err)
		}
		if err := r2.app.PutTransaction(domain.Transaction{
			ID: "tx-d2", AccountID: "acc-1", Desc: "Coffee", Date: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC), Amount: money.New(-650, "USD"),
		}); err != nil {
			t.Fatal(err)
		}
		r2.syncer.Committed(ctx, kernel.Receipt{Command: "transactions.add"})

		// Sync both devices; neither side should lose anything and no conflict should arise.
		if err := r2.api.SyncNow(ctx); err != nil {
			t.Fatalf("r2 SyncNow: %v", err)
		}
		if c, _ := r2.api.Conflict(ctx); c.ID != "" {
			t.Fatalf("disjoint edits raised unexpected conflict: %+v", c)
		}
		if err := r1.api.SyncNow(ctx); err != nil {
			t.Fatalf("r1 follow-up SyncNow: %v", err)
		}

		for label, app := range map[string]*appstate.App{"device 1": r1.app, "device 2": r2.app} {
			accs := accountIDsAndBalances(app)
			if accs["acc-1"] != 10000 || accs["acc-d1"] != 30000 || accs["acc-d2"] != 50000 {
				t.Errorf("%s missing accounts after disjoint combine: %v", label, accs)
			}
			txns := map[string]int64{}
			for _, tx := range app.Transactions() {
				txns[tx.ID] = tx.Amount.Amount
			}
			if txns["tx-d1"] != -4500 || txns["tx-d2"] != -650 {
				t.Errorf("%s missing transactions after disjoint combine: %v", label, txns)
			}
		}
	})

	t.Run("overlapping edit pauses in conflict and ResolveCombine keeps disjoint work from both sides", func(t *testing.T) {
		r1 := newEdgeRig(t, nil, 10000, "dev-ov1")
		r1.startSync(t, "")
		wsID := r1.srv.onlyWorkspaceID(t)

		r2 := newEdgeRig(t, r1.srv, -1, "dev-ov2")
		r2.startSync(t, wsID)

		// Device 1 edits acc-1 and adds acc-only-1.
		if err := r1.app.PutAccount(edgeAccount("acc-1", "Checking", 15000)); err != nil {
			t.Fatal(err)
		}
		if err := r1.app.PutAccount(edgeAccount("acc-only-1", "Owner Only", 11100)); err != nil {
			t.Fatal(err)
		}
		r1.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.edit"})
		if err := r1.api.SyncNow(ctx); err != nil {
			t.Fatalf("r1 SyncNow: %v", err)
		}

		// Device 2 also edits acc-1 and adds acc-only-2.
		if err := r2.app.PutAccount(edgeAccount("acc-1", "Checking", 22000)); err != nil {
			t.Fatal(err)
		}
		if err := r2.app.PutAccount(edgeAccount("acc-only-2", "Partner Only", 22200)); err != nil {
			t.Fatal(err)
		}
		r2.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.edit"})
		if err := r2.api.SyncNow(ctx); err != nil {
			t.Fatalf("r2 SyncNow: %v", err)
		}

		// Must pause in SyncConflict (Unsynced == true), NOT silently overwrite server.
		st2, err := r2.api.SyncStatus(ctx)
		if err != nil || st2.State != settings.SyncConflict {
			t.Fatalf("overlapping edits did not pause in SyncConflict: (%+v, %v)", st2, err)
		}
		if unsynced, _ := r2.syncer.Unsynced(); !unsynced {
			t.Fatal("Unsynced() = false while SyncConflict is open")
		}
		conflict, err := r2.api.Conflict(ctx)
		if err != nil || conflict.ID == "" {
			t.Fatalf("Conflict() = (%+v, %v)", conflict, err)
		}

		if err := r2.api.Resolve(ctx, conflict.ID, settings.ResolveCombine); err != nil {
			t.Fatalf("Resolve(ResolveCombine): %v", err)
		}
		if err := r1.api.SyncNow(ctx); err != nil {
			t.Fatalf("r1 SyncNow after combine: %v", err)
		}

		// Both devices must retain both disjoint accounts (acc-only-1 and acc-only-2).
		for label, app := range map[string]*appstate.App{"device 1": r1.app, "device 2": r2.app} {
			accs := accountIDsAndBalances(app)
			if accs["acc-only-1"] != 11100 || accs["acc-only-2"] != 22200 {
				t.Errorf("%s lost disjoint account on ResolveCombine: %v", label, accs)
			}
		}
	})
}

// Point 6: lastCursor must NEVER advance before records are safely queued in the outbox,
// concurrent Committed/ApplyRemoteChanges must not skip local edits or race under -race,
// and store.ErrCaptureExpired must fall back to EnqueueSnapshot so pruned edits still sync.
func TestCursorNeverSkipsRecordsAndHandlesCaptureExpired(t *testing.T) {
	ctx := t.Context()

	t.Run("drawer failure during Committed keeps cursor behind until retry succeeds", func(t *testing.T) {
		r1 := newEdgeRig(t, nil, 10000, "dev-cur1")
		r1.startSync(t, "")
		wsID := r1.srv.onlyWorkspaceID(t)

		// Fail outbox write on first Committed call.
		r1.drawer.setWriteErr(errors.New("outbox full"))
		if err := r1.app.PutAccount(edgeAccount("acc-failed-enq", "During Outbox Error", 88800)); err != nil {
			t.Fatal(err)
		}
		r1.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		r1.drawer.setWriteErr(nil)

		// Next commit succeeds and must pick up BOTH acc-failed-enq and acc-after.
		if err := r1.app.PutAccount(edgeAccount("acc-after", "After Recovery", 22200)); err != nil {
			t.Fatal(err)
		}
		r1.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := r1.api.SyncNow(ctx); err != nil {
			t.Fatalf("r1 SyncNow: %v", err)
		}

		// Device 2 pulls and verifies neither account was skipped.
		r2 := newEdgeRig(t, r1.srv, -1, "dev-cur2")
		r2.startSync(t, wsID)
		got := accountIDsAndBalances(r2.app)
		if got["acc-failed-enq"] != 88800 || got["acc-after"] != 22200 {
			t.Fatalf("device 2 missing un-enqueued account: %v", got)
		}
	})

	t.Run("ErrCaptureExpired falls back to snapshot enqueue without dropping local edits", func(t *testing.T) {
		r1 := newEdgeRig(t, nil, 10000, "dev-exp1")
		r1.startSync(t, "")
		wsID := r1.srv.onlyWorkspaceID(t)

		// Write a new account and prune capture history past lastCursor so ChangesSince
		// returns store.ErrCaptureExpired.
		if err := r1.app.PutAccount(edgeAccount("acc-pruned", "Post-Prune", 77700)); err != nil {
			t.Fatal(err)
		}
		cur, err := r1.app.Store().ChangeCursor()
		if err != nil {
			t.Fatal(err)
		}
		if err := r1.app.Store().PruneChanges(cur); err != nil {
			t.Fatal(err)
		}

		r1.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := r1.api.SyncNow(ctx); err != nil {
			t.Fatalf("r1 SyncNow after ErrCaptureExpired: %v", err)
		}

		r2 := newEdgeRig(t, r1.srv, -1, "dev-exp2")
		r2.startSync(t, wsID)
		got := accountIDsAndBalances(r2.app)
		if got["acc-pruned"] != 77700 {
			t.Fatalf("device 2 missing account after ErrCaptureExpired snapshot fallback: %v", got)
		}
	})

	t.Run("concurrent Committed and ApplyRemoteChanges under -race lose zero edits", func(t *testing.T) {
		r1 := newEdgeRig(t, nil, 10000, "dev-race1")
		r1.startSync(t, "")
		wsID := r1.srv.onlyWorkspaceID(t)

		r2 := newEdgeRig(t, r1.srv, -1, "dev-race2")
		r2.startSync(t, wsID)

		// Device 1 pushes 5 remote accounts.
		for i := range 5 {
			id := fmt.Sprintf("rem-%d", i)
			if err := r1.app.PutAccount(edgeAccount(id, "Remote "+id, int64((i+1)*1000))); err != nil {
				t.Fatal(err)
			}
		}
		r1.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := r1.api.SyncNow(ctx); err != nil {
			t.Fatalf("r1 push remote batch: %v", err)
		}

		// Concurrently on Device 2: pull remote batch while committing 5 local accounts directly
		// through SQLiteStore (single-conn mutex-safe) + syncer.Committed.
		var wg sync.WaitGroup
		var syncErr, localErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			syncErr = r2.api.SyncNow(ctx)
		}()
		go func() {
			defer wg.Done()
			for i := range 5 {
				id := fmt.Sprintf("loc-%d", i)
				if err := r2.app.Store().PutAccount(edgeAccount(id, "Local "+id, int64((i+1)*2000))); err != nil {
					localErr = err
					return
				}
				r2.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			}
		}()
		wg.Wait()
		if syncErr != nil {
			t.Fatalf("concurrent SyncNow: %v", syncErr)
		}
		if localErr != nil {
			t.Fatalf("concurrent local PutAccount: %v", localErr)
		}

		// Flush any remaining local edits and converge both devices.
		r2.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := r2.api.SyncNow(ctx); err != nil {
			t.Fatalf("r2 final SyncNow: %v", err)
		}
		if err := r1.api.SyncNow(ctx); err != nil {
			t.Fatalf("r1 final SyncNow: %v", err)
		}

		for label, app := range map[string]*appstate.App{"device 1": r1.app, "device 2": r2.app} {
			accs := accountIDsAndBalances(app)
			for i := range 5 {
				remID := fmt.Sprintf("rem-%d", i)
				locID := fmt.Sprintf("loc-%d", i)
				if accs[remID] != int64((i+1)*1000) {
					t.Errorf("%s missing %s: %v", label, remID, accs)
				}
				if accs[locID] != int64((i+1)*2000) {
					t.Errorf("%s missing %s: %v", label, locID, accs)
				}
			}
		}
	})

	t.Run("ReplayFromAt and LoadAt reject intervening local writes and return in-tx cursor", func(t *testing.T) {
		r1 := newEdgeRig(t, nil, 10000, "dev-at-1")
		r2 := newEdgeRig(t, nil, 10000, "dev-at-2")

		// Prepare one remote change from r1.
		cur1, err := r1.app.Store().ChangeCursor()
		if err != nil {
			t.Fatal(err)
		}
		if err := r1.app.PutAccount(edgeAccount("rem-at", "Remote At", 5500)); err != nil {
			t.Fatal(err)
		}
		_, remoteChanges, err := r1.app.Store().ChangesSince(cur1)
		if err != nil {
			t.Fatal(err)
		}
		snap, err := r1.app.ExportJSON()
		if err != nil {
			t.Fatal(err)
		}

		// Record r2's base cursor, then write a local edit before applying remote changes/snapshot.
		base, err := r2.app.Store().ChangeCursor()
		if err != nil {
			t.Fatal(err)
		}
		if err := r2.app.PutAccount(edgeAccount("loc-before", "Local Before", 9100)); err != nil {
			t.Fatal(err)
		}
		if _, err := r2.app.SaveChangesOfOthersAt(remoteChanges, nil, base); !errors.Is(err, store.ErrStaleCommit) {
			t.Fatalf("SaveChangesOfOthersAt with stale base err = %v, want store.ErrStaleCommit", err)
		}
		if _, err := r2.app.ImportJSONWithBlobsAt(snap, base); !errors.Is(err, store.ErrStaleCommit) {
			t.Fatalf("ImportJSONWithBlobsAt with stale base err = %v, want store.ErrStaleCommit", err)
		}

		// Applying at the current cursor succeeds and returns the exact in-tx cursor,
		// so any local edit committed right after remains strictly above afterCur.
		nowCur, err := r2.app.Store().ChangeCursor()
		if err != nil {
			t.Fatal(err)
		}
		afterCur, err := r2.app.SaveChangesOfOthersAt(remoteChanges, nil, nowCur)
		if err != nil {
			t.Fatalf("SaveChangesOfOthersAt at current cursor: %v", err)
		}
		if err := r2.app.PutAccount(edgeAccount("loc-after", "Local After", 9200)); err != nil {
			t.Fatal(err)
		}
		_, postChanges, err := r2.app.Store().ChangesSince(afterCur)
		if err != nil {
			t.Fatal(err)
		}
		foundAfter := false
		for _, ch := range postChanges {
			if ch.Table == "accounts" && ch.ID == "loc-after" {
				foundAfter = true
			}
		}
		if !foundAfter {
			t.Fatalf("ChangesSince(afterCur=%d) missed loc-after: %+v", afterCur, postChanges)
		}

		// Same guarantee for ImportJSONWithBlobsAt.
		snapBase, err := r2.app.Store().ChangeCursor()
		if err != nil {
			t.Fatal(err)
		}
		snapAfter, err := r2.app.ImportJSONWithBlobsAt(snap, snapBase)
		if err != nil {
			t.Fatalf("ImportJSONWithBlobsAt at current cursor: %v", err)
		}
		if err := r2.app.PutAccount(edgeAccount("loc-after-snap", "Local After Snap", 9300)); err != nil {
			t.Fatal(err)
		}
		_, postSnapChanges, err := r2.app.Store().ChangesSince(snapAfter)
		if err != nil {
			t.Fatal(err)
		}
		foundAfterSnap := false
		for _, ch := range postSnapChanges {
			if ch.Table == "accounts" && ch.ID == "loc-after-snap" {
				foundAfterSnap = true
			}
		}
		if !foundAfterSnap {
			t.Fatalf("ChangesSince(snapAfter=%d) missed loc-after-snap: %+v", snapAfter, postSnapChanges)
		}
	})
}
