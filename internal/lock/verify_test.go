// SPDX-License-Identifier: MIT

package lock_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

func TestVerifyChecksPasscodeWhileUnlocked(t *testing.T) {
	ctx := t.Context()
	w := start(t, empty())

	// Lock is off -> ProblemNoLock.
	if err := w.Verify(ctx, first); err == nil {
		t.Fatal("Verify when lock is off should fail")
	} else {
		var inv *kernel.InvalidError
		if !errors.As(err, &inv) || len(inv.Problems) == 0 || inv.Problems[0].Code != settings.ProblemNoLock {
			t.Fatalf("Verify when off err = %v, want ProblemNoLock", err)
		}
	}

	// Turn lock on; device stays open/unlocked.
	if err := w.SetPasscode(ctx, settings.PasscodeDraft{New: first}); err != nil {
		t.Fatalf("SetPasscode: %v", err)
	}
	if w.Locked() {
		t.Fatal("expected device to remain unlocked after SetPasscode")
	}

	// Wrong passcode fails with ProblemPasscode.
	if err := w.Verify(ctx, "wrong-typo"); err == nil {
		t.Fatal("Verify with typo should fail")
	} else {
		var inv *kernel.InvalidError
		if !errors.As(err, &inv) || len(inv.Problems) == 0 || inv.Problems[0].Code != settings.ProblemPasscode {
			t.Fatalf("Verify typo err = %v, want ProblemPasscode", err)
		}
	}

	// Right passcode succeeds.
	if err := w.Verify(ctx, first); err != nil {
		t.Fatalf("Verify with right passcode: %v", err)
	}
}

func TestCloseAndHasPasscodeLifecycle(t *testing.T) {
	ctx := t.Context()
	w := start(t, empty())

	if w.HasPasscode() {
		t.Fatal("HasPasscode() = true before SetPasscode")
	}
	if _, err := w.Close([]byte("hello")); err == nil {
		t.Fatal("Close succeeded without passcode")
	}

	if err := w.SetPasscode(ctx, settings.PasscodeDraft{New: first}); err != nil {
		t.Fatalf("SetPasscode: %v", err)
	}
	if !w.HasPasscode() {
		t.Fatal("HasPasscode() = false after SetPasscode")
	}
	closed, err := w.Close([]byte("sync-payload"))
	if err != nil {
		t.Fatalf("Close: %v", err)
	}
	opened, err := w.Open(closed)
	if err != nil || !bytes.Equal(opened, []byte("sync-payload")) {
		t.Fatalf("Open(Close) = (%q, %v), want sync-payload", opened, err)
	}

	if err := w.LockNow(ctx); err != nil {
		t.Fatalf("LockNow: %v", err)
	}
	if w.HasPasscode() {
		t.Fatal("HasPasscode() = true while locked")
	}
	if _, err := w.Close([]byte("secret")); err == nil {
		t.Fatal("Close succeeded while locked")
	}

	if err := w.Unlock(ctx, first); err != nil {
		t.Fatalf("Unlock: %v", err)
	}
	if !w.HasPasscode() {
		t.Fatal("HasPasscode() = false after Unlock")
	}
	if opened, err := w.Open(closed); err != nil || !bytes.Equal(opened, []byte("sync-payload")) {
		t.Fatalf("Open after Unlock = (%q, %v)", opened, err)
	}
}
