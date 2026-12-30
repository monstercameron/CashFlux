// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// S1: Every saved change must be recorded as unsent so it is never silently lost when
// savedThrough moves on.
func TestReview3S1SavedChangesAlwaysRecordedUnsent(t *testing.T) {
	forBothWays(t, testReview3S1SavedChangesAlwaysRecordedUnsent)
}

func testReview3S1SavedChangesAlwaysRecordedUnsent(t *testing.T, useWire bool) {
	t.Run("(a) other account signed in during save, right account again delivers change", func(t *testing.T) {
		r2WithTimeout(t, 15*time.Second, func(ctx context.Context) {
			srv := newR2ServerWay(t, useWire)
			devA := bootR2Device(t, ctx, srv, "r3-s1a-a", r2BootOpts{setPasscode: true})
			if err := devA.app.PutAccount(edgeAccount("acc-1", "Checking", 10000)); err != nil {
				t.Fatal(err)
			}
			devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devA.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			devA.signInAndStart(ctx, srv, "s1a-right", true, "")
			wsID := r2ServerWorkspaceID(t, ctx, devA)

			devB := bootR2Device(t, ctx, srv, "r3-s1a-b", r2BootOpts{setPasscode: true})
			devB.signInAndStart(ctx, srv, "s1a-right", false, wsID)

			// Another account signs in on the shared connection.Tab (household sync state for
			// s1a-right remains enabled on disk).
			found, err := devB.tab.Find(ctx, srv.secure.URL, false)
			if err != nil {
				t.Fatalf("devB tab.Find: %v", err)
			}
			if _, err := devB.tab.SignOut(ctx); err != nil {
				t.Fatalf("devB tab.SignOut: %v", err)
			}
			if _, err := devB.tab.SignIn(ctx, found, connection.Way{
				Kind:     connection.WithNewAccount,
				Name:     "s1a-other",
				Password: r2Password,
			}); err != nil {
				t.Fatalf("devB tab.SignIn(other): %v", err)
			}

			// Person makes a change and Keeper saves it while the other account is signed in.
			if err := devB.app.PutAccount(edgeAccount("acc-other-acct", "During Other Account", 51000)); err != nil {
				t.Fatal(err)
			}
			devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			devB.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devB.keeper.Save(ctx); err != nil {
				t.Fatalf("devB Save while other account signed in: %v", err)
			}

			// Switch connection.Tab back to the right account and sync — no further edits.
			if _, err := devB.tab.SignOut(ctx); err != nil {
				t.Fatalf("devB tab.SignOut(other): %v", err)
			}
			if _, err := devB.tab.SignIn(ctx, found, connection.Way{
				Kind:     connection.WithPassword,
				Name:     "s1a-right",
				Password: r2Password,
			}); err != nil {
				t.Fatalf("devB tab.SignIn(right): %v", err)
			}
			if err := devB.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devB SyncNow after right account returns: %v", err)
			}
			if err := devA.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devA SyncNow: %v", err)
			}
			if got := accountIDsAndBalances(devA.app); got["acc-other-acct"] != 51000 {
				t.Fatalf("change saved while another account was signed in never arrived on devA: %v (S1a)", got)
			}
		})
	})

	t.Run("(b) change made by editor then viewer becomes active before save still arrives", func(t *testing.T) {
		r2WithTimeout(t, 15*time.Second, func(ctx context.Context) {
			srv := newR2ServerWay(t, useWire)
			devA := bootR2Device(t, ctx, srv, "r3-s1b-a", r2BootOpts{setPasscode: true})
			if err := devA.app.PutAccount(edgeAccount("acc-1", "Checking", 10000)); err != nil {
				t.Fatal(err)
			}
			devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devA.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			devA.signInAndStart(ctx, srv, "s1b-user", true, "")
			wsID := r2ServerWorkspaceID(t, ctx, devA)

			var canEdit atomic.Bool
			canEdit.Store(true)
			devB := bootR2Device(t, ctx, srv, "r3-s1b-b", r2BootOpts{setPasscode: true, canEdit: &canEdit})
			devB.signInAndStart(ctx, srv, "s1b-user", false, wsID)

			// Editor makes an allowed change, then switches to a viewer BEFORE Keeper saves.
			if err := devB.app.PutAccount(edgeAccount("acc-before-viewer", "Allowed Before Viewer", 52000)); err != nil {
				t.Fatal(err)
			}
			devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			devB.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})

			canEdit.Store(false)
			if err := devB.keeper.Save(ctx); err != nil {
				t.Fatalf("devB Save after viewer became active: %v", err)
			}

			// Sync runs while viewer is active: the already-allowed saved change must be
			// recorded and delivered (not dropped).
			if err := devB.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devB SyncNow as viewer: %v", err)
			}
			if err := devA.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devA SyncNow: %v", err)
			}
			if got := accountIDsAndBalances(devA.app); got["acc-before-viewer"] != 52000 {
				t.Fatalf("change made before viewer became active never arrived on devA: %v (S1b)", got)
			}
		})
	})

	t.Run("(c) change during slow first StartSync creating arrives without another change", func(t *testing.T) {
		r2WithTimeout(t, 15*time.Second, func(ctx context.Context) {
			srv := newR2ServerWay(t, useWire)
			devA := bootR2Device(t, ctx, srv, "r3-s1c1-a", r2BootOpts{setPasscode: true, autoSync: true})
			if err := devA.app.PutAccount(edgeAccount("acc-1", "Base", 10000)); err != nil {
				t.Fatal(err)
			}
			devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devA.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			if err := devA.syncer.FindServer(ctx, srv.secure.URL); err != nil {
				t.Fatalf("devA FindServer: %v", err)
			}
			if err := devA.syncer.SignIn(ctx, settings.SignInDraft{Name: "s1c-create", Password: r2Password, New: true}); err != nil {
				t.Fatalf("devA SignIn: %v", err)
			}
			if err := devA.syncer.Unlock(ctx, r2Passcode); err != nil {
				t.Fatalf("devA Unlock: %v", err)
			}

			// Pause StartSync("") during its initial PutSnapshot upload (after ExportRedactedJSON
			// has already captured the initial snapshot, and BEFORE savePersisted runs).
			entered := make(chan struct{})
			release := make(chan struct{})
			var once sync.Once
			devA.caller.setHook(func(callCtx context.Context, method string) error {
				if method == backendrpc.MethodBlobSyncPutSnapshot {
					once.Do(func() { close(entered) })
					select {
					case <-release:
					case <-callCtx.Done():
						return callCtx.Err()
					}
				}
				return nil
			})

			startDone := make(chan error, 1)
			go func() {
				startDone <- devA.syncer.StartSync(ctx, "")
			}()

			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal("slow StartSync(create) never reached upload RPC")
			}

			// Make and save a new change while first StartSync("") is still in flight.
			if err := devA.app.PutAccount(edgeAccount("acc-during-create", "During Create", 53000)); err != nil {
				close(release)
				t.Fatal(err)
			}
			devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			devA.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devA.keeper.Save(ctx); err != nil {
				close(release)
				t.Fatalf("devA Save during slow StartSync(create): %v", err)
			}

			close(release)
			devA.caller.setHook(nil)
			if err := <-startDone; err != nil {
				t.Fatalf("devA StartSync(create): %v", err)
			}

			wsID := r2ServerWorkspaceID(t, ctx, devA)
			devB := bootR2Device(t, ctx, srv, "r3-s1c1-b", r2BootOpts{setPasscode: true})
			devB.signInAndStart(ctx, srv, "s1c-create", false, wsID)

			// Wait for the change to arrive on devB WITHOUT making another change on devA.
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				if got := accountIDsAndBalances(devB.app); got["acc-during-create"] == 53000 {
					return
				}
				_ = devB.syncer.SyncNow(ctx)
				time.Sleep(50 * time.Millisecond)
			}
			t.Fatalf("change saved during slow first StartSync(create) never arrived on devB without another change: %v (S1c)", accountIDsAndBalances(devB.app))
		})
	})

	t.Run("(c) change during slow first StartSync joining arrives without another change", func(t *testing.T) {
		r2WithTimeout(t, 15*time.Second, func(ctx context.Context) {
			srv := newR2ServerWay(t, useWire)
			devA := bootR2Device(t, ctx, srv, "r3-s1c2-a", r2BootOpts{setPasscode: true})
			if err := devA.app.PutAccount(edgeAccount("acc-1", "Base", 10000)); err != nil {
				t.Fatal(err)
			}
			devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devA.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			devA.signInAndStart(ctx, srv, "s1c-join", true, "")
			wsID := r2ServerWorkspaceID(t, ctx, devA)

			devB := bootR2Device(t, ctx, srv, "r3-s1c2-b", r2BootOpts{setPasscode: true, autoSync: true})
			if err := devB.syncer.FindServer(ctx, srv.secure.URL); err != nil {
				t.Fatalf("devB FindServer: %v", err)
			}
			if err := devB.syncer.SignIn(ctx, settings.SignInDraft{Name: "s1c-join", Password: r2Password}); err != nil {
				t.Fatalf("devB SignIn: %v", err)
			}
			if err := devB.syncer.Unlock(ctx, r2Passcode); err != nil {
				t.Fatalf("devB Unlock: %v", err)
			}

			// Pause StartSync(wsID) during its first pull BEFORE savePersisted runs.
			entered := make(chan struct{})
			release := make(chan struct{})
			var once sync.Once
			devB.caller.setHook(func(callCtx context.Context, method string) error {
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

			startDone := make(chan error, 1)
			go func() {
				startDone <- devB.syncer.StartSync(ctx, wsID)
			}()

			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal("slow StartSync(join) never reached ListChanges")
			}

			// Make and save a new change on devB while first StartSync(wsID) is in flight.
			if err := devB.app.PutAccount(edgeAccount("acc-during-join", "During Join", 54000)); err != nil {
				close(release)
				t.Fatal(err)
			}
			devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			devB.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devB.keeper.Save(ctx); err != nil {
				close(release)
				t.Fatalf("devB Save during slow StartSync(join): %v", err)
			}

			close(release)
			devB.caller.setHook(nil)
			if err := <-startDone; err != nil {
				t.Fatalf("devB StartSync(join): %v", err)
			}
			if c, err := devB.syncer.Conflict(ctx); err == nil && c.ID != "" {
				if err := devB.syncer.Resolve(ctx, c.ID, settings.ResolveCombine); err != nil {
					t.Fatalf("devB ResolveCombine: %v", err)
				}
			}

			// Wait for the change to arrive on devA WITHOUT making another change on devB.
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				_ = devA.syncer.SyncNow(ctx)
				if got := accountIDsAndBalances(devA.app); got["acc-during-join"] == 54000 {
					return
				}
				time.Sleep(50 * time.Millisecond)
			}
			t.Fatalf("change saved during slow first StartSync(join) never arrived on devA without another change: devA=%v devB=%v (S1c)",
				accountIDsAndBalances(devA.app), accountIDsAndBalances(devB.app))
		})
	})

	t.Run("(d) read error of sync state during save never silently drops change", func(t *testing.T) {
		r2WithTimeout(t, 15*time.Second, func(ctx context.Context) {
			srv := newR2ServerWay(t, useWire)
			devA := bootR2Device(t, ctx, srv, "r3-s1d-a", r2BootOpts{setPasscode: true})
			if err := devA.app.PutAccount(edgeAccount("acc-1", "Base", 10000)); err != nil {
				t.Fatal(err)
			}
			devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devA.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			devA.signInAndStart(ctx, srv, "s1d-user", true, "")
			wsID := r2ServerWorkspaceID(t, ctx, devA)

			devB := bootR2Device(t, ctx, srv, "r3-s1d-b", r2BootOpts{setPasscode: true})
			devB.signInAndStart(ctx, srv, "s1d-user", false, wsID)

			if err := devB.app.PutAccount(edgeAccount("acc-read-err", "During State Read Error", 55000)); err != nil {
				t.Fatal(err)
			}
			devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			devB.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})

			// Fail reading the persisted sync state once during Keeper.Save.
			var failedOnce atomic.Bool
			devB.drawer.setFailGet(func(name string) error {
				if strings.HasPrefix(name, "cashflux:websync-state:") && failedOnce.CompareAndSwap(false, true) {
					return errors.New("injected sync-state read error")
				}
				return nil
			})
			_ = devB.keeper.Save(ctx)
			devB.drawer.setFailGet(nil)
			if !failedOnce.Load() {
				t.Fatal("test setup did not hit cashflux:websync-state: read during Save")
			}

			// After the transient read error clears, saving and syncing must deliver acc-read-err.
			if err := devB.keeper.Save(ctx); err != nil {
				t.Fatalf("devB recovery Save: %v", err)
			}
			if err := devB.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devB SyncNow: %v", err)
			}
			if err := devA.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devA SyncNow: %v", err)
			}
			if got := accountIDsAndBalances(devA.app); got["acc-read-err"] != 55000 {
				t.Fatalf("change saved during sync-state read error was dropped and never arrived on devA: %v (S1d)", got)
			}
		})
	})
}

// S2: An old unsent entry left before StopSync or SignOut must NEVER overwrite a newer
// value entered while off after starting sync again.
func TestReview3S2OldUnsentNeverBeatsNewerAfterStopOrSignOut(t *testing.T) {
	forBothWays(t, testReview3S2OldUnsentNeverBeatsNewerAfterStopOrSignOut)
}

func testReview3S2OldUnsentNeverBeatsNewerAfterStopOrSignOut(t *testing.T, useWire bool) {
	runCase := func(t *testing.T, viaSignOut bool, user string) {
		r2WithTimeout(t, 15*time.Second, func(ctx context.Context) {
			srv := newR2ServerWay(t, useWire)
			devA := bootR2Device(t, ctx, srv, "r3-s2-a-"+user, r2BootOpts{setPasscode: true})
			if err := devA.app.PutAccount(edgeAccount("acc-x", "Account X", 1000)); err != nil {
				t.Fatal(err)
			}
			devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devA.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			devA.signInAndStart(ctx, srv, user, true, "")
			wsID := r2ServerWorkspaceID(t, ctx, devA)

			devB := bootR2Device(t, ctx, srv, "r3-s2-b-"+user, r2BootOpts{setPasscode: true})
			devB.signInAndStart(ctx, srv, user, false, wsID)

			// Go offline on devB, set X=1, and save (writes X=1 into UnsentBook).
			devB.caller.setHook(func(context.Context, string) error {
				return errors.New("offline")
			})
			if err := devB.app.PutAccount(edgeAccount("acc-x", "Account X", 100)); err != nil {
				t.Fatal(err)
			}
			devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.edit"})
			devB.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.edit"})
			if err := devB.keeper.Save(ctx); err != nil {
				t.Fatalf("devB Save(X=1): %v", err)
			}

			// Stop sync or sign out while X=1 is still unsent.
			if viaSignOut {
				if _, err := devB.syncer.SignOut(ctx); err != nil {
					t.Fatalf("devB SignOut: %v", err)
				}
			} else {
				if err := devB.syncer.StopSync(ctx); err != nil {
					t.Fatalf("devB StopSync: %v", err)
				}
			}

			// While sync is off, change X to 2 and save.
			if err := devB.app.PutAccount(edgeAccount("acc-x", "Account X", 200)); err != nil {
				t.Fatal(err)
			}
			devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.edit"})
			if err := devB.keeper.Save(ctx); err != nil {
				t.Fatalf("devB Save(X=2): %v", err)
			}

			// Come back online and start syncing the same server household again.
			devB.caller.setHook(nil)
			if viaSignOut {
				if err := devB.syncer.FindServer(ctx, srv.secure.URL); err != nil {
					t.Fatalf("devB FindServer again: %v", err)
				}
				if err := devB.syncer.SignIn(ctx, settings.SignInDraft{Name: user, Password: r2Password}); err != nil {
					t.Fatalf("devB SignIn again: %v", err)
				}
			}
			if err := devB.syncer.Unlock(ctx, r2Passcode); err != nil {
				t.Fatalf("devB Unlock again: %v", err)
			}
			if err := devB.syncer.StartSync(ctx, wsID); err != nil {
				t.Fatalf("devB StartSync again: %v", err)
			}
			if c, err := devB.syncer.Conflict(ctx); err == nil && c.ID != "" {
				if err := devB.syncer.Resolve(ctx, c.ID, settings.ResolveHere); err != nil {
					t.Fatalf("devB ResolveHere: %v", err)
				}
			}
			if err := devB.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devB SyncNow: %v", err)
			}
			if err := devA.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devA SyncNow: %v", err)
			}
			if err := devB.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devB follow-up SyncNow: %v", err)
			}

			gotA := accountIDsAndBalances(devA.app)
			gotB := accountIDsAndBalances(devB.app)
			if gotA["acc-x"] != 200 || gotB["acc-x"] != 200 {
				t.Fatalf("stale unsent X=1 beat newer X=2 (viaSignOut=%v): devA=%v devB=%v (S2)", viaSignOut, gotA, gotB)
			}
		})
	}

	t.Run("via StopSync", func(t *testing.T) { runCase(t, false, "s2-stop") })
	t.Run("via SignOut", func(t *testing.T) { runCase(t, true, "s2-signout") })
}

// S3: A single failure while switching or replacing the household must refuse the switch
// cleanly instead of dropping the error and losing unsent records.
func TestReview3S3SwitchHouseholdRefusesOnSingleFailureWithoutLosingData(t *testing.T) {
	forBothWays(t, testReview3S3SwitchHouseholdRefusesOnSingleFailureWithoutLosingData)
}

func testReview3S3SwitchHouseholdRefusesOnSingleFailureWithoutLosingData(t *testing.T, useWire bool) {
	t.Run("single drawer error during enter refuses instead of dropping unsent snapshot", func(t *testing.T) {
		r2WithTimeout(t, 15*time.Second, func(ctx context.Context) {
			srv := newR2ServerWay(t, useWire)
			devA := bootR2Device(t, ctx, srv, "r3-s3a-a", r2BootOpts{setPasscode: true})
			if err := devA.app.PutAccount(edgeAccount("acc-1", "Original", 10000)); err != nil {
				t.Fatal(err)
			}
			devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devA.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			devA.signInAndStart(ctx, srv, "s3a-user", true, "")
			wsID := r2ServerWorkspaceID(t, ctx, devA)

			devB := bootR2Device(t, ctx, srv, "r3-s3a-b", r2BootOpts{setPasscode: true})
			devB.signInAndStart(ctx, srv, "s3a-user", false, wsID)

			// Save a safety copy holding acc-restored, then revert local state before calling GoBack (-> device.enter).
			origRaw, err := devB.app.ExportJSON()
			if err != nil {
				t.Fatal(err)
			}
			if err := devB.app.PutAccount(edgeAccount("acc-restored", "Restored Copy", 61000)); err != nil {
				t.Fatal(err)
			}
			rawCopy, err := devB.app.ExportJSON()
			if err != nil {
				t.Fatal(err)
			}
			if err := devB.dev.KeepSyncCopies(ctx, rawCopy, rawCopy); err != nil {
				t.Fatalf("KeepSyncCopies: %v", err)
			}
			safety, err := devB.dev.Safety(ctx)
			if err != nil || len(safety.Copies) == 0 {
				t.Fatalf("Safety: (%+v, %v)", safety, err)
			}
			copyID := safety.Copies[0].ID

			// Revert in-memory state back to just acc-1 before calling GoBack.
			if err := devB.app.OpenJSON(origRaw); err != nil {
				t.Fatal(err)
			}
			devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.revert"})
			if err := devB.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}

			// Fail reading cashflux:workspaces once inside device.enter (after GoBack's outer
			// books read). device.enter must return an error, NOT drop bErr and skip KeepUnsent.
			var reads atomic.Int32
			devB.drawer.setFailGet(func(name string) error {
				if name == "cashflux:workspaces" {
					// Fail on the 2nd read (the d.books() inside device.enter).
					if reads.Add(1) == 2 {
						return errors.New("injected workspaces read error in enter")
					}
				}
				return nil
			})
			_, goBackErr := devB.dev.GoBack(ctx, copyID)
			devB.drawer.setFailGet(nil)
			if goBackErr == nil {
				// Even if GoBack succeeded, the restored copy MUST still sync to devA (never silently skipped).
				if err := devB.syncer.SyncNow(ctx); err != nil {
					t.Fatalf("devB SyncNow after GoBack: %v", err)
				}
				if err := devA.syncer.SyncNow(ctx); err != nil {
					t.Fatalf("devA SyncNow after GoBack: %v", err)
				}
				if got := accountIDsAndBalances(devA.app); got["acc-restored"] != 61000 {
					t.Fatalf("device.enter dropped bErr and skipped KeepUnsent: devA=%v devB=%v (S3)", got, accountIDsAndBalances(devB.app))
				}
			}
		})
	})

	t.Run("single failure during OpenBook switch refuses and loses nothing", func(t *testing.T) {
		r2WithTimeout(t, 15*time.Second, func(ctx context.Context) {
			srv := newR2ServerWay(t, useWire)
			devA := bootR2Device(t, ctx, srv, "r3-s3b-a", r2BootOpts{setPasscode: true})
			if err := devA.app.PutAccount(edgeAccount("acc-a", "Household A", 10000)); err != nil {
				t.Fatal(err)
			}
			devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devA.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			devA.signInAndStart(ctx, srv, "s3b-user", true, "")
			wsID := r2ServerWorkspaceID(t, ctx, devA)

			devB := bootR2Device(t, ctx, srv, "r3-s3b-b", r2BootOpts{setPasscode: true})
			devB.signInAndStart(ctx, srv, "s3b-user", false, wsID)

			// Create second local household book-b and return to default (A).
			if err := devB.dev.AddBook(ctx, "book-b", "Second"); err != nil {
				t.Fatalf("AddBook: %v", err)
			}
			if err := devB.app.PutAccount(edgeAccount("acc-b", "Household B", 20000)); err != nil {
				t.Fatal(err)
			}
			devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devB.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			if err := devB.dev.OpenBook(ctx, "default"); err != nil {
				t.Fatalf("OpenBook(default): %v", err)
			}

			// Make an unsaved change on A, then fail sync-state read during OpenBook("book-b").
			if err := devB.app.PutAccount(edgeAccount("acc-a-unsaved", "Unsaved Before Switch", 62000)); err != nil {
				t.Fatal(err)
			}
			devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})

			var stateReadFailed atomic.Bool
			devB.drawer.setFailGet(func(name string) error {
				if strings.HasPrefix(name, "cashflux:websync-state:") && stateReadFailed.CompareAndSwap(false, true) {
					return errors.New("injected sync-state read error on switch")
				}
				return nil
			})
			switchErr := devB.dev.OpenBook(ctx, "book-b")
			devB.drawer.setFailGet(nil)
			if !stateReadFailed.Load() {
				t.Fatal("test setup did not hit cashflux:websync-state: read during OpenBook")
			}
			if switchErr == nil {
				t.Fatal("OpenBook succeeded despite KeepUnsent sync-state read error during switch (S3)")
			}

			// Household A must still be open with acc-a-unsaved intact; retry switch and sync.
			if got := accountIDsAndBalances(devB.app); got["acc-a-unsaved"] != 62000 {
				t.Fatalf("failed switch lost unsaved account on A: %v (S3)", got)
			}
			if err := devB.dev.OpenBook(ctx, "book-b"); err != nil {
				t.Fatalf("retry OpenBook(book-b): %v", err)
			}
			if err := devB.dev.OpenBook(ctx, "default"); err != nil {
				t.Fatalf("reopen default: %v", err)
			}
			if err := devB.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devB SyncNow: %v", err)
			}
			if err := devA.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devA SyncNow: %v", err)
			}
			if got := accountIDsAndBalances(devA.app); got["acc-a-unsaved"] != 62000 {
				t.Fatalf("devA missing acc-a-unsaved after recovered switch: %v (S3)", got)
			}
		})
	})
}

// S4: With a server that does not answer, SyncStatus must return immediately from cache
// (never blocking on network RPCs), and 20 rapid calls must make at most 1 refresh request.
func TestReview3S4SyncStatusNeverBlocksAndCoalescesOffline(t *testing.T) {
	forBothWays(t, testReview3S4SyncStatusNeverBlocksAndCoalescesOffline)
}

func testReview3S4SyncStatusNeverBlocksAndCoalescesOffline(t *testing.T, useWire bool) {
	r2WithTimeout(t, 12*time.Second, func(ctx context.Context) {
		srv := newR2ServerWay(t, useWire)
		devA := bootR2Device(t, ctx, srv, "r3-s4-a", r2BootOpts{setPasscode: true})
		if err := devA.app.PutAccount(edgeAccount("acc-1", "Checking", 10000)); err != nil {
			t.Fatal(err)
		}
		devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := devA.keeper.Save(ctx); err != nil {
			t.Fatal(err)
		}
		devA.signInAndStart(ctx, srv, "s4-user", true, "")
		devA.syncer.Close()

		// Reopen fresh from disk so SyncStatus has an empty in-memory devices/households cache.
		reopened := bootR2Device(t, ctx, srv, "r3-s4-a", r2BootOpts{
			disk: devA.disk,
			ck:   devA.ck,
			jar:  devA.jar,
		})

		// Make the server hang on ListDevices and ListWorkspaces until the request context ends.
		var deviceReqs, householdReqs atomic.Int32
		release := make(chan struct{})
		defer close(release)
		reopened.caller.setHook(func(callCtx context.Context, method string) error {
			switch method {
			case backendrpc.MethodAuthListDevices:
				deviceReqs.Add(1)
			case backendrpc.MethodSyncListWorkspaces, backendrpc.MethodBlobSyncListWorkspaces:
				householdReqs.Add(1)
			default:
				return nil
			}
			select {
			case <-release:
				return errors.New("server closed")
			case <-callCtx.Done():
				return callCtx.Err()
			}
		})

		start := time.Now()
		for i := range 20 {
			callCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			_, err := reopened.syncer.SyncStatus(callCtx)
			cancel()
			if err != nil {
				t.Fatalf("SyncStatus call %d returned error: %v (S4)", i+1, err)
			}
		}
		elapsed := time.Since(start)
		if elapsed > 500*time.Millisecond {
			t.Fatalf("20 SyncStatus calls blocked for %v on an unanswered server (want immediate return <500ms) (S4)", elapsed)
		}
		// Give any background refresh goroutine a brief moment to launch so the counter reflects it.
		time.Sleep(50 * time.Millisecond)
		if got := deviceReqs.Load(); got > 1 {
			t.Fatalf("20 SyncStatus calls fired %d ListDevices requests, want <=1 (S4)", got)
		}
		if got := householdReqs.Load(); got > 1 {
			t.Fatalf("20 SyncStatus calls fired %d ListWorkspaces requests, want <=1 (S4)", got)
		}
	})
}
