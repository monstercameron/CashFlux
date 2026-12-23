// SPDX-License-Identifier: MIT

package atrest

import (
	"bytes"
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/keyring"
)

func TestKeyServicePasskeyWrapLifecycle(t *testing.T) {
	store := &memoryKeyStore{}
	scope := keyring.LocalScope("")
	credA := []byte("credential-alpha")
	saltA := bytes.Repeat([]byte{0x11}, 32)
	prfA := bytes.Repeat([]byte{0x22}, keyring.PRFOutputSize)
	credB := []byte("credential-beta")
	saltB := bytes.Repeat([]byte{0x33}, 32)
	prfB := bytes.Repeat([]byte{0x44}, keyring.PRFOutputSize)

	s, err := OpenKeyService(store, scope, "ws-1", false)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	// Passkey wrap requires App Lock to be enabled.
	if err := s.SetPasskey(credA, saltA, prfA); !errors.Is(err, ErrInvalidKeyState) {
		t.Fatalf("SetPasskey without AppLock: got %v, want ErrInvalidKeyState", err)
	}
	if err := s.EnableAppLock("blue kite 7"); err != nil {
		t.Fatalf("enable lock: %v", err)
	}
	if _, _, ok := PasskeyWrap(s.State()); ok {
		t.Fatal("PasskeyWrap reported true before SetPasskey")
	}

	env, err := s.Seal("cashflux:dataset", []byte("secret household"))
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if err := s.SetPasskey(credA, saltA, prfA); err != nil {
		t.Fatalf("SetPasskey: %v", err)
	}
	gotCred, gotSalt, ok := PasskeyWrap(s.State())
	if !ok || !bytes.Equal(gotCred, credA) || !bytes.Equal(gotSalt, saltA) {
		t.Fatalf("PasskeyWrap = (%x, %x, %v)", gotCred, gotSalt, ok)
	}

	// Lock and reopen cold: public metadata still exposes credential ID & PRF salt.
	s.Lock()
	if err := s.SetPasskey(credB, saltB, prfB); !errors.Is(err, ErrLocked) {
		t.Fatalf("SetPasskey while locked: got %v, want ErrLocked", err)
	}
	cold, err := OpenKeyService(store, scope, "ws-1", true)
	if err != nil {
		t.Fatalf("reopen cold: %v", err)
	}
	gotCred, gotSalt, ok = PasskeyWrap(cold.State())
	if !ok || !bytes.Equal(gotCred, credA) || !bytes.Equal(gotSalt, saltA) {
		t.Fatalf("cold PasskeyWrap = (%x, %x, %v)", gotCred, gotSalt, ok)
	}
	// Wrong PRF or wrong credential ID fails without losing data.
	if err := cold.UnlockPasskey(credA, bytes.Repeat([]byte{0x99}, keyring.PRFOutputSize)); !errors.Is(err, keyring.ErrUnwrapFailed) && !errors.Is(err, keyring.ErrAuthenticationFailed) {
		t.Fatalf("wrong PRF: %v", err)
	}
	if err := cold.UnlockPasskey(credB, prfA); !errors.Is(err, keyring.ErrWrapNotFound) {
		t.Fatalf("wrong cred: %v", err)
	}
	if err := cold.UnlockPasskey(credA, prfA); err != nil {
		t.Fatalf("UnlockPasskey: %v", err)
	}
	plain, err := cold.Open("cashflux:dataset", env)
	if err != nil || string(plain) != "secret household" {
		t.Fatalf("open after passkey unlock: %q, %v", plain, err)
	}

	// Replacing passkey drops the old credential.
	if err := cold.SetPasskey(credB, saltB, prfB); err != nil {
		t.Fatalf("replace passkey: %v", err)
	}
	cold.Lock()
	if err := cold.UnlockPasskey(credA, prfA); !errors.Is(err, keyring.ErrWrapNotFound) {
		t.Fatalf("old cred after replace: %v", err)
	}
	if err := cold.UnlockPasskey(credB, prfB); err != nil {
		t.Fatalf("new cred unlock: %v", err)
	}

	// RemovePasskey clears it and is idempotent.
	revBefore := cold.State().Revision
	if err := cold.RemovePasskey(); err != nil {
		t.Fatalf("RemovePasskey: %v", err)
	}
	if _, _, ok := PasskeyWrap(cold.State()); ok {
		t.Fatal("PasskeyWrap still present after RemovePasskey")
	}
	revAfter := cold.State().Revision
	if revAfter != revBefore+1 {
		t.Fatalf("revision = %d, want %d", revAfter, revBefore+1)
	}
	if err := cold.RemovePasskey(); err != nil || cold.State().Revision != revAfter {
		t.Fatalf("second RemovePasskey: err=%v rev=%d", err, cold.State().Revision)
	}

	// ChangePasscode and DisableAppLock both clear any registered passkey wrap.
	if err := cold.SetPasskey(credA, saltA, prfA); err != nil {
		t.Fatalf("re-add passkey: %v", err)
	}
	if err := cold.ChangePasscode("green boat 9"); err != nil {
		t.Fatalf("ChangePasscode: %v", err)
	}
	if _, _, ok := PasskeyWrap(cold.State()); ok {
		t.Fatal("ChangePasscode left passkey wrap behind")
	}
	if err := cold.SetPasskey(credA, saltA, prfA); err != nil {
		t.Fatalf("re-add passkey 2: %v", err)
	}
	if err := cold.DisableAppLock(); err != nil {
		t.Fatalf("DisableAppLock: %v", err)
	}
	if _, _, ok := PasskeyWrap(cold.State()); ok {
		t.Fatal("DisableAppLock left passkey wrap behind")
	}
}
