// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/server"
)

// TestWrongPasscodeDoesNotAskTheServerAgainAndAgain: a page reads the state each
// time it is told of a change. A state that starts a new question to the server
// each time never comes to rest.
func TestWrongPasscodeDoesNotAskTheServerAgainAndAgain(t *testing.T) {
	ctx := t.Context()
	srv, spy := newWireLabelServer(t)
	first := newRealDeviceRig(t, srv, "dev-first", true)
	putTestAccount(t, first.app, "acc", "Cash", 100, "USD")
	if err := first.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := first.syncer.SignIn(ctx, settings.SignInDraft{Name: "looper", Password: realPassword, New: true}); err != nil {
		t.Fatal(err)
	}
	if err := first.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	if err := first.syncer.StartSync(ctx, ""); err != nil {
		t.Fatal(err)
	}

	second := newRealDeviceRig(t, srv, "dev-second", true)
	if err := second.lck.SetPasscode(ctx, settings.PasscodeDraft{Old: realPasscode, New: "other passcode 99"}); err != nil {
		t.Fatal(err)
	}
	if err := second.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := second.syncer.SignIn(ctx, settings.SignInDraft{Name: "looper", Password: realPassword}); err != nil {
		t.Fatal(err)
	}
	if err := second.syncer.Unlock(ctx, "other passcode 99"); err != nil {
		t.Fatal(err)
	}
	there := waitServerHouseholds(t, ctx, second)
	if err := second.syncer.StartSync(ctx, there[0].ID); err == nil {
		t.Fatal("joined with the wrong passcode")
	}
	if _, err := second.syncer.SyncStatus(ctx); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	before := spy.listCalls.Load()
	for range 20 {
		if _, err := second.syncer.SyncStatus(ctx); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if asked := spy.listCalls.Load() - before; asked > 1 {
		t.Errorf("20 looks at the state asked the server %d times, want at most 1", asked)
	}
}

// TestOldNamesShowBeforeThePasscode: a name from before the encryption is not a
// secret from its owner, and without it two households cannot be told apart.
func TestOldNamesShowBeforeThePasscode(t *testing.T) {
	ctx := t.Context()
	srv, _ := newWireLabelServer(t)
	rig := newRealDeviceRig(t, srv, "dev-old", true)
	lck := &stubLock{passcode: realPasscode}
	syncer := newSyncOver(rig, lck)
	defer syncer.Close()
	if err := syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := syncer.SignIn(ctx, settings.SignInDraft{Name: "older", Password: realPassword, New: true}); err != nil {
		t.Fatal(err)
	}
	user, _, _, err := srv.store.GetLocalUserByUsername("older")
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.store.PutWorkspace(server.Workspace{ID: "ws-old", UserID: user.ID, Name: "Lake house", Version: 1, UpdatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	syncer.ForgetPasscode()
	waitForHouseholdName(t, ctx, syncer, "Lake house")
}
