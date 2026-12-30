// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/websync"
)

type judgeLock struct {
	unitLock
}

func (l *judgeLock) PassphraseProblem() string {
	if !l.on || l.locked {
		return ""
	}
	return settings.PassphraseProblem(l.passcode)
}

func (l *judgeLock) Is(passcode string) bool {
	return l.on && !l.locked && passcode != "" && l.passcode == passcode
}

func TestLockGoesAllowedForViewerAndFailedPasscodeDoesNotWait(t *testing.T) {
	ctx := t.Context()
	srv := newUnitServer()

	// Editor starts a synced household.
	edApp, _ := newTestApp(nil, false)
	edLock := &judgeLock{unitLock: unitLock{on: true, passcode: longPasscode}}
	edDrawer := newUnitDrawer("Family")
	ed := websync.New(websync.Options{
		App: edApp, Tab: newUnitTab(srv), Drawer: edDrawer, Lock: edLock, Cipher: unitCipher{},
		Copies: &unitCopies{}, CanEdit: func() bool { return true },
		AllowUpload: true, DeviceID: "dev-editor",
		After: func(time.Duration, func()) {},
	})
	t.Cleanup(ed.Close)
	if err := ed.FindServer(ctx, "https://sync.example"); err != nil {
		t.Fatal(err)
	}
	if err := ed.SignIn(ctx, settings.SignInDraft{Name: "ed", Password: "correct-horse-battery", New: true}); err != nil {
		t.Fatal(err)
	}
	if err := ed.Unlock(ctx, longPasscode); err != nil {
		t.Fatal(err)
	}
	if err := ed.StartSync(ctx, ""); err != nil {
		t.Fatal(err)
	}
	srv.mu.Lock()
	var wsID string
	for id := range srv.workspaces {
		wsID = id
	}
	srv.mu.Unlock()

	// Simulate PasscodeChanges called before a SetPasscode that subsequently failed,
	// so the lock is still open with longPasscode while Reseal=true was persisted.
	if err := ed.PasscodeChanges(ctx, longPasscode); err != nil {
		t.Fatalf("PasscodeChanges: %v", err)
	}
	st, err := ed.SyncStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Protection == settings.ProtectionWaits {
		t.Fatalf("failed SetPasscode (lock still open with old passcode) reported ProtectionWaits")
	}

	// Now simulate SetPasscode succeeding (lock switched to secondPasscode before reseal).
	edLock.passcode = secondPasscode
	st, err = ed.SyncStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Protection != settings.ProtectionWaits {
		t.Fatalf("changed passcode before reseal: Protection = %q, want %q", st.Protection, settings.ProtectionWaits)
	}

	// Viewer joins, confirms StopSync stays ErrForbidden, and confirms LockGoes succeeds.
	canEdit := true
	vApp, _ := newTestApp(nil, false)
	vLock := &judgeLock{unitLock: unitLock{on: true, passcode: longPasscode}}
	vDrawer := newUnitDrawer("Family")
	viewer := websync.New(websync.Options{
		App: vApp, Tab: newUnitTab(srv), Drawer: vDrawer, Lock: vLock, Cipher: unitCipher{},
		Copies: &unitCopies{}, CanEdit: func() bool { return canEdit },
		AllowUpload: true, DeviceID: "dev-viewer-lock",
		After: func(time.Duration, func()) {},
	})
	t.Cleanup(viewer.Close)
	if err := viewer.FindServer(ctx, "https://sync.example"); err != nil {
		t.Fatal(err)
	}
	if err := viewer.SignIn(ctx, settings.SignInDraft{Name: "ed", Password: "correct-horse-battery"}); err != nil {
		t.Fatal(err)
	}
	if err := viewer.Unlock(ctx, longPasscode); err != nil {
		t.Fatal(err)
	}
	if err := viewer.StartSync(ctx, wsID); err != nil {
		t.Fatal(err)
	}
	canEdit = false

	if err := viewer.StopSync(ctx); !errors.Is(err, kernel.ErrForbidden) {
		t.Fatalf("viewer StopSync err = %v, want ErrForbidden", err)
	}
	if err := viewer.LockGoes(ctx); err != nil {
		t.Fatalf("viewer LockGoes err = %v, want nil", err)
	}
	if viewer.Syncing() {
		t.Fatal("viewer Syncing() = true after LockGoes")
	}
}
