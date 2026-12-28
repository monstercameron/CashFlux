// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/serverlink"
)

// The answer to deleting the copy on the server never comes. The page says so after 15 seconds, sync stays on, and
// pressing the button again deletes the copy. This device keeps everything.
func TestDeletingTheServerCopyWithoutAnAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, tab, app := member(t, newUnitServer(), "Wallet")
		if err := s.StartSync(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
		synctest.Wait() // the device listens now, and the next call is the one that deletes
		tab.quiet = tab.calls.Load() + 1
		began := time.Now()
		if err := s.DeleteServerCopy(t.Context(), "Family"); !refusedAs(err, settings.ProblemSilentDelete) || time.Since(began) != 15*time.Second {
			t.Errorf("after %s: %v", time.Since(began), err)
		}
		if !s.Syncing() {
			t.Error("sync is off, and nobody knows whether the copy is gone")
		}
		if err := s.DeleteServerCopy(t.Context(), "Family"); err != nil || s.Syncing() {
			t.Errorf("again: %v, sync on %v", err, s.Syncing())
		}
		if got := accountsOf(app); got != "Wallet" {
			t.Errorf("this device has %q", got)
		}
	})
}

// The real server has deleted its copy, and this device did not hear of it. The next sync does not bring the copy back,
// and deleting it again only turns sync off.
func TestTheServerCopyIsDeletedOnce(t *testing.T) {
	ctx, srv := t.Context(), newRealSyncServer(t, true)
	home := newRealDeviceRig(t, srv, "dev-home", true)
	putTestAccount(t, home.app, "acc-1", "Wallet", 10000, "USD")
	for _, err := range []error{
		home.syncer.FindServer(ctx, srv.secure.URL), home.syncer.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: realPassword, New: true}),
		home.syncer.Unlock(ctx, realPasscode), home.syncer.StartSync(ctx, ""),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	calls := serverlink.Calls{Door: home.tab}
	copies := func() (ids []string) {
		var list backendrpc.ListSealedWorkspacesResponse
		if err := calls.Invoke(ctx, home.tab.Who(), backendrpc.MethodBlobSyncListWorkspaces, backendrpc.ListSealedWorkspacesRequest{}, &list); err != nil {
			t.Fatal(err)
		}
		for _, each := range list.Workspaces {
			if !each.Deleted {
				ids = append(ids, each.ID)
			}
		}
		return ids
	}
	before := copies()
	if len(before) != 1 {
		t.Fatalf("the server has %q", before)
	}
	if err := calls.Invoke(ctx, home.tab.Who(), backendrpc.MethodBlobSyncDelete, backendrpc.BlobSyncDeleteWorkspaceRequest{Workspace: before[0]}, &backendrpc.BlobSyncDeleteWorkspaceResponse{}); err != nil {
		t.Fatal(err)
	}

	putTestAccount(t, home.app, "acc-2", "Savings", 5000, "USD")
	if err := home.syncer.SyncNow(ctx); err == nil || len(copies()) != 0 {
		t.Errorf("syncing after that: %v, copies %q", err, copies())
	}
	now, err := home.syncer.SyncStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := home.syncer.DeleteServerCopy(ctx, now.Household); err != nil || home.syncer.Syncing() || len(copies()) != 0 {
		t.Errorf("deleting it again: %v, sync on %v, copies %q", err, home.syncer.Syncing(), copies())
	}
	if got := accountsOf(home.app); got != "Savings Wallet" {
		t.Errorf("this device has %q", got)
	}
}
