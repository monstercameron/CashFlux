// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/serverlink"
)

// Review-4 A: A damaged sync state record (unparseable JSON) must NEVER block saving
// the household or prevent re-enabling sync. A change saves and survives reload,
// SyncStatus reports sync is not on, StartSync works again, and everything arrives.
func TestReview4ADamagedSyncStateRecoversCleanly(t *testing.T) {
	forBothWays(t, testReview4ADamagedSyncStateRecoversCleanly)
}

func testReview4ADamagedSyncStateRecoversCleanly(t *testing.T, useWire bool) {
	r2WithTimeout(t, 15*time.Second, func(ctx context.Context) {
		srv := newR2ServerWay(t, useWire)
		devA := bootR2Device(t, ctx, srv, "r4-a-devA", r2BootOpts{setPasscode: true})
		if err := devA.app.PutAccount(edgeAccount("acc-1", "Checking", 10000)); err != nil {
			t.Fatal(err)
		}
		devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := devA.keeper.Save(ctx); err != nil {
			t.Fatal(err)
		}
		devA.signInAndStart(ctx, srv, "r4a-user", true, "")
		wsID := r2ServerWorkspaceID(t, ctx, devA)

		diskB := newR2Disk()
		ckB := &r2ConnKeeper{}
		devB := bootR2Device(t, ctx, srv, "r4-a-devB", r2BootOpts{disk: diskB, ck: ckB, setPasscode: true})
		devB.signInAndStart(ctx, srv, "r4a-user", false, wsID)
		devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.sync"})
		if err := devB.keeper.Save(ctx); err != nil {
			t.Fatalf("devB initial Save: %v", err)
		}
		jarB := devB.jar
		devB.syncer.Close()

		// Corrupt the persisted sync state record with unparseable JSON on disk.
		if err := devB.drawer.Set(map[string]string{"cashflux:websync-state:default": "{damaged-json"}); err != nil {
			t.Fatalf("corrupt sync state: %v", err)
		}

		// Reopen Device B with the damaged sync state, make a change, and save.
		reopened := bootR2Device(t, ctx, srv, "r4-a-devB", r2BootOpts{disk: diskB, ck: ckB, jar: jarB})
		if err := reopened.app.PutAccount(edgeAccount("acc-after-damage", "After Damage", 71000)); err != nil {
			t.Fatal(err)
		}
		reopened.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		reopened.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := reopened.keeper.Save(ctx); err != nil {
			t.Fatalf("Save failed with damaged sync state record: %v (Review-4 A)", err)
		}
		reopened.syncer.Close()

		// Reload again: the saved change must be present and SyncStatus must report sync is not on.
		reloaded := bootR2Device(t, ctx, srv, "r4-a-devB", r2BootOpts{disk: diskB, ck: ckB, jar: jarB})
		if got := accountIDsAndBalances(reloaded.app); got["acc-after-damage"] != 71000 {
			t.Fatalf("reloaded household missing saved change after damaged sync state: %v (Review-4 A)", got)
		}
		st, err := reloaded.syncer.SyncStatus(ctx)
		if err != nil {
			t.Fatalf("SyncStatus with damaged sync state returned error: %v (Review-4 A)", err)
		}
		if reloaded.syncer.Syncing() || (st.State != settings.SyncOff && st.State != settings.SyncSetup) {
			t.Fatalf("SyncStatus with damaged sync state = (syncing=%v, state=%q), want sync not on (Review-4 A)",
				reloaded.syncer.Syncing(), st.State)
		}

		// StartSync must work again and deliver everything to Device A.
		if err := reloaded.syncer.Unlock(ctx, r2Passcode); err != nil {
			t.Fatalf("Unlock after damaged sync state: %v (Review-4 A)", err)
		}
		if err := reloaded.syncer.StartSync(ctx, wsID); err != nil {
			t.Fatalf("StartSync after damaged sync state failed: %v (Review-4 A)", err)
		}
		if c, err := reloaded.syncer.Conflict(ctx); err == nil && c.ID != "" {
			if err := reloaded.syncer.Resolve(ctx, c.ID, settings.ResolveCombine); err != nil {
				t.Fatalf("ResolveCombine after damaged sync state: %v", err)
			}
		}
		if err := reloaded.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("reloaded SyncNow: %v", err)
		}
		if err := devA.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("devA SyncNow: %v", err)
		}
		gotA := accountIDsAndBalances(devA.app)
		gotB := accountIDsAndBalances(reloaded.app)
		if gotA["acc-1"] != 10000 || gotA["acc-after-damage"] != 71000 {
			t.Fatalf("devA missing accounts after recovery from damaged sync state: devA=%v devB=%v (Review-4 A)", gotA, gotB)
		}
		if gotB["acc-1"] != 10000 || gotB["acc-after-damage"] != 71000 {
			t.Fatalf("reloaded devB missing accounts after recovery: devA=%v devB=%v (Review-4 A)", gotA, gotB)
		}
	})
}

// Review-4 B: Calling StartSync while sync is already on, with a waiting offline change,
// and StartSync fails (after another change is made while StartSync is in flight):
// when the connection returns, BOTH the offline waiting change AND the in-flight change
// must arrive on the server — tested both with the same server household and with another.
func TestReview4BFailedStartSyncWhileAlreadyOnPreservesWaitingAndInFlightChanges(t *testing.T) {
	forBothWays(t, testReview4BFailedStartSyncWhileAlreadyOnPreservesWaitingAndInFlightChanges)
}

func testReview4BFailedStartSyncWhileAlreadyOnPreservesWaitingAndInFlightChanges(t *testing.T, useWire bool) {
	runCase := func(t *testing.T, otherHousehold bool, user string) {
		r2WithTimeout(t, 15*time.Second, func(ctx context.Context) {
			srv := newR2ServerWay(t, useWire)
			devA := bootR2Device(t, ctx, srv, "r4-b-a-"+user, r2BootOpts{setPasscode: true})
			if err := devA.app.PutAccount(edgeAccount("acc-1", "Base", 10000)); err != nil {
				t.Fatal(err)
			}
			devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devA.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			devA.signInAndStart(ctx, srv, user, true, "")
			ws1 := r2ServerWorkspaceID(t, ctx, devA)

			targetWS := ws1
			if otherHousehold {
				devOther := bootR2Device(t, ctx, srv, "r4-b-other-"+user, r2BootOpts{setPasscode: true})
				if err := devOther.app.PutAccount(edgeAccount("acc-ws2", "Other Household", 20000)); err != nil {
					t.Fatal(err)
				}
				devOther.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
				if err := devOther.keeper.Save(ctx); err != nil {
					t.Fatal(err)
				}
				devOther.signInAndStart(ctx, srv, user, false, "")
				var resp backendrpc.ListSealedWorkspacesResponse
				if err := (serverlink.Calls{Door: devOther.tab}).Invoke(ctx, devOther.tab.Who(), backendrpc.MethodBlobSyncListWorkspaces, backendrpc.ListSealedWorkspacesRequest{}, &resp); err != nil {
					t.Fatalf("devOther ListWorkspaces: %v", err)
				}
				for _, ws := range resp.Workspaces {
					if !ws.Deleted && ws.ID != ws1 {
						targetWS = ws.ID
						break
					}
				}
				if targetWS == ws1 {
					t.Fatalf("failed to create distinct second server household: workspaces=%+v", resp.Workspaces)
				}
				devOther.syncer.Close()
			}

			devB := bootR2Device(t, ctx, srv, "r4-b-b-"+user, r2BootOpts{setPasscode: true})
			devB.signInAndStart(ctx, srv, user, false, ws1)

			// Go offline on devB and make a waiting change while already syncing ws1.
			devB.caller.setHook(func(context.Context, string) error {
				return errors.New("offline")
			})
			if err := devB.app.PutAccount(edgeAccount("acc-offline", "Waiting Offline", 81000)); err != nil {
				t.Fatal(err)
			}
			devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			devB.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devB.keeper.Save(ctx); err != nil {
				t.Fatalf("devB Save(acc-offline): %v", err)
			}

			// StartSync while already on (same ws1 or other ws2): allow ListWorkspaces so it
			// enters the sync run, pause on ListChanges while acc-during-start is saved, then fail.
			entered := make(chan struct{})
			release := make(chan struct{})
			var once sync.Once
			devB.caller.setHook(func(callCtx context.Context, method string) error {
				if method == backendrpc.MethodSyncListWorkspaces || method == backendrpc.MethodBlobSyncListWorkspaces {
					return nil
				}
				if method == backendrpc.MethodBlobSyncListChanges {
					once.Do(func() { close(entered) })
					select {
					case <-release:
						return errors.New("injected network failure during StartSync")
					case <-callCtx.Done():
						return callCtx.Err()
					}
				}
				return errors.New("offline")
			})

			startDone := make(chan error, 1)
			go func() {
				startDone <- devB.syncer.StartSync(ctx, targetWS)
			}()

			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal("StartSync never reached ListChanges")
			}

			// Make and save a second change while the failing StartSync is in flight.
			if err := devB.app.PutAccount(edgeAccount("acc-during-start", "During Failing StartSync", 82000)); err != nil {
				close(release)
				t.Fatal(err)
			}
			devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			devB.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devB.keeper.Save(ctx); err != nil {
				close(release)
				t.Fatalf("devB Save(acc-during-start): %v", err)
			}

			close(release)
			startErr := <-startDone
			if startErr == nil {
				t.Fatal("StartSync unexpectedly succeeded despite injected failure")
			}

			// Connection returns: sync devB and devA; BOTH changes must arrive in ws1.
			devB.caller.setHook(nil)
			if err := devB.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devB SyncNow after connection returns: %v (Review-4 B)", err)
			}
			if c, err := devB.syncer.Conflict(ctx); err == nil && c.ID != "" {
				if err := devB.syncer.Resolve(ctx, c.ID, settings.ResolveCombine); err != nil {
					t.Fatalf("devB ResolveCombine: %v", err)
				}
			}
			if err := devA.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devA SyncNow: %v", err)
			}

			gotA := accountIDsAndBalances(devA.app)
			if gotA["acc-offline"] != 81000 || gotA["acc-during-start"] != 82000 {
				t.Fatalf("missing changes after failed StartSync (otherHousehold=%v): devA=%v devB=%v (Review-4 B)",
					otherHousehold, gotA, accountIDsAndBalances(devB.app))
			}
		})
	}

	t.Run("same household on server", func(t *testing.T) { runCase(t, false, "r4b-same") })
	t.Run("another household on server", func(t *testing.T) { runCase(t, true, "r4b-other") })
}
