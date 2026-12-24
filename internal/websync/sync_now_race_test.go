// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/websync"
)

type hookedHousehold struct {
	base    websync.SyncHousehold
	onApply func()
}

var _ websync.SyncHousehold = (*hookedHousehold)(nil)

func (h *hookedHousehold) ExportForSync(expectedBookID string) ([]byte, error) {
	return h.base.ExportForSync(expectedBookID)
}

func (h *hookedHousehold) ApplySyncAt(ctx context.Context, expectedBookID string, checkWaiting func() bool, apply func(base uint64) (uint64, error)) error {
	wrapped := apply
	if h.onApply != nil {
		wrapped = func(base uint64) (uint64, error) {
			after, err := apply(base)
			if err != nil {
				return 0, err
			}
			h.onApply()
			return after, nil
		}
	}
	return h.base.ApplySyncAt(ctx, expectedBookID, checkWaiting, wrapped)
}

// TestApplySyncConcurrentLocalEditNeverLostToOtherDevice reproduces the exact failure mode seen in
// TestRealServerPoints1And2CombineConflictAndSafetyCopies: when devB commits a local edit right
// after remote apply commits devA's change inside ApplySync, devB must NOT swallow its own edit
// into savedThrough/PruneChanges. Both devices must end with all 3 accounts, and SyncNow must
// never report SyncDone on devA while devB's edit is missing.
func TestApplySyncConcurrentLocalEditNeverLostToOtherDevice(t *testing.T) {
	forBothWays(t, testApplySyncConcurrentLocalEditNeverLostToOtherDevice)
}

func testApplySyncConcurrentLocalEditNeverLostToOtherDevice(t *testing.T, useWire bool) {
	ctx := t.Context()
	srv := newR2ServerWay(t, useWire)

	devA := bootR2Device(t, ctx, srv, "race-q2-a", r2BootOpts{setPasscode: true})
	if err := devA.app.PutAccount(edgeAccount("acc-shared", "Main", 10000)); err != nil {
		t.Fatal(err)
	}
	devA.signInAndStart(ctx, srv, "raceq2", true, "")
	wsID := r2ServerWorkspaceID(t, ctx, devA)

	devB := bootR2Device(t, ctx, srv, "race-q2-b", r2BootOpts{setPasscode: true})
	devB.signInAndStart(ctx, srv, "raceq2", false, wsID)

	// Rebuild devB's syncer with a household hook that commits acc-from-b right after remote apply
	// finishes inside ApplySync (before ApplySync reads ChangeCursor / exports / calls took).
	devB.syncer.Close()
	var injected sync.Once
	var devBPtr *device.Device = devB.dev
	hh := &hookedHousehold{
		base: r2LateHousehold{dev: &devBPtr},
		onApply: func() {
			injected.Do(func() {
				if err := devB.app.Store().PutAccount(edgeAccount("acc-from-b", "B Savings", 35000)); err != nil {
					t.Errorf("inject acc-from-b: %v", err)
				}
			})
		},
	}
	syncerB := websync.New(websync.Options{
		App:         devB.app,
		Tab:         devB.tab,
		Drawer:      devB.drawer,
		Lock:        devB.lck,
		Cipher:      r2Cipher{},
		Copies:      r2LateCopies{dev: &devBPtr},
		Household:   hh,
		Save:        devB.keeper.Save,
		Alone:       devB.keeper.Alone,
		AllowUpload: true,
		DeviceID:    devB.devID,
		After:       func(time.Duration, func()) {},
	})
	t.Cleanup(syncerB.Close)
	devB.syncer = syncerB
	devB.dev = device.New(devB.app, device.Options{
		Drawer:     devB.drawer,
		Lock:       devB.lck,
		Sync:       syncerB,
		KeepUnsent: syncerB.KeepUnsent,
		Observers:  []kernel.Observer{devB.keeper, syncerB},
	})
	devBPtr = devB.dev
	if _, err := devB.keeper.Open(ctx, devB.dev); err != nil {
		t.Fatalf("reopen devB keeper: %v", err)
	}
	if err := devB.syncer.Start(ctx); err != nil {
		t.Fatalf("restart devB syncer: %v", err)
	}

	// devA pushes acc-from-a.
	if err := devA.app.PutAccount(edgeAccount("acc-from-a", "A Savings", 25000)); err != nil {
		t.Fatal(err)
	}
	devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
	if err := devA.keeper.Save(ctx); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("devA push acc-from-a: %v", err)
	}

	// devB pulls acc-from-a (hook injects acc-from-b right after remote apply).
	if err := devB.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("devB SyncNow pull: %v", err)
	}
	// Follow-up SyncNow on both devices (mirrors user pressing Sync now twice).
	if err := devB.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("devB SyncNow follow-up: %v", err)
	}
	if err := devA.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("devA SyncNow pull B: %v", err)
	}
	if err := devB.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("devB SyncNow third: %v", err)
	}
	if err := devA.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("devA SyncNow third: %v", err)
	}
	gotA := accountIDsAndBalances(devA.app)
	gotB := accountIDsAndBalances(devB.app)
	stA, _ := devA.syncer.SyncStatus(ctx)
	stB, _ := devB.syncer.SyncStatus(ctx)
	if len(gotB) != 3 {
		t.Fatalf("devB accounts = %v (state=%q), want 3", gotB, stB.State)
	}
	if len(gotA) != 3 {
		t.Fatalf("devA accounts = %v (state=%q, devB state=%q), want 3 (acc-from-b permanently stranded on devB)", gotA, stA.State, stB.State)
	}
	if stA.State != settings.SyncDone || stB.State != settings.SyncDone {
		t.Fatalf("statuses after convergence: devA=%q devB=%q, want both SyncDone", stA.State, stB.State)
	}
	// Confirm on a brand-new 3rd device that acc-from-b actually reached the server.
	devC := bootR2Device(t, ctx, srv, "race-q2-c", r2BootOpts{setPasscode: true})
	devC.signInAndStart(ctx, srv, "raceq2", false, wsID)
	gotC := accountIDsAndBalances(devC.app)
	if gotC["acc-from-b"] != 35000 || len(gotC) != 3 {
		t.Fatalf("server missing acc-from-b (devC=%v)", gotC)
	}
}

// TestSyncNowWaitsForInFlightWatchRound proves that when a Watch-triggered receive began BEFORE
// devB pushed a new account, calling devA.syncer.SyncNow while that receive is blocked does not
// return nil until devA has pulled devB's account.
func TestSyncNowWaitsForInFlightWatchRound(t *testing.T) {
	forBothWays(t, testSyncNowWaitsForInFlightWatchRound)
}

func testSyncNowWaitsForInFlightWatchRound(t *testing.T, useWire bool) {
	r2WithTimeout(t, 15*time.Second, func(ctx context.Context) {
		srv := newR2ServerWay(t, useWire)

		devA := bootR2Device(t, ctx, srv, "race-q1-a", r2BootOpts{setPasscode: true})
		if err := devA.app.PutAccount(edgeAccount("acc-shared", "Main", 10000)); err != nil {
			t.Fatal(err)
		}
		devA.signInAndStart(ctx, srv, "raceq1", true, "")
		wsID := r2ServerWorkspaceID(t, ctx, devA)

		devB := bootR2Device(t, ctx, srv, "race-q1-b", r2BootOpts{setPasscode: true})
		devB.signInAndStart(ctx, srv, "raceq1", false, wsID)

		// Gate devA's next ListChanges (from an in-flight receive round started BEFORE devB pushes acc-2).
		entered := make(chan struct{})
		release := make(chan struct{})
		var once sync.Once
		devA.caller.setHook(func(callCtx context.Context, method string) error {
			if method == backendrpc.MethodBlobSyncListChanges {
				once.Do(func() { close(entered) })
				select {
				case <-release:
				case <-callCtx.Done():
					return callCtx.Err()
				}
			}
			return nil
		})

		// devB pushes acc-1; start an in-flight SyncNow on devA (representing a Watch receive already running).
		if err := devB.app.PutAccount(edgeAccount("acc-1", "One", 11000)); err != nil {
			t.Fatal(err)
		}
		devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := devB.keeper.Save(ctx); err != nil {
			t.Fatal(err)
		}
		if err := devB.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("devB push acc-1: %v", err)
		}

		firstDone := make(chan error, 1)
		go func() {
			firstDone <- devA.syncer.SyncNow(ctx)
		}()

		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal("in-flight receive never entered ListChanges")
		}

		// While devA's first receive is still blocked, devB pushes acc-2, then devA calls SyncNow.
		if err := devB.app.PutAccount(edgeAccount("acc-2", "Two", 22000)); err != nil {
			t.Fatal(err)
		}
		devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := devB.keeper.Save(ctx); err != nil {
			t.Fatal(err)
		}
		if err := devB.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("devB push acc-2: %v", err)
		}

		syncDone := make(chan error, 1)
		go func() {
			syncDone <- devA.syncer.SyncNow(ctx)
		}()

		// Release the first receive's blocked ListChanges so both finish.
		devA.caller.setHook(nil)
		close(release)

		if err := <-firstDone; err != nil {
			t.Fatalf("devA first receive: %v", err)
		}
		if err := <-syncDone; err != nil {
			t.Fatalf("devA SyncNow: %v", err)
		}
		gotA := accountIDsAndBalances(devA.app)
		stA, err := devA.syncer.SyncStatus(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if gotA["acc-1"] != 11000 || gotA["acc-2"] != 22000 {
			t.Fatalf("devA SyncNow returned nil (state=%q) without all server accounts: %v", stA.State, gotA)
		}
		if stA.State != settings.SyncDone {
			t.Fatalf("devA status after SyncNow = %q, want SyncDone", stA.State)
		}
	})
}
