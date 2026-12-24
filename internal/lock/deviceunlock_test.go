// SPDX-License-Identifier: MIT

package lock_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/lock"
	"github.com/monstercameron/CashFlux/internal/saved"
)

// fakeDeviceUnlock simulates a WebAuthn PRF authenticator plus keyring passkey wrap on shared storage.
type fakeDeviceUnlock struct {
	mu         sync.Mutex
	available  bool
	regErr     error
	authErr    error
	storeErr   error
	removeErr  error
	nextCredID []byte
	nextSalt   []byte
	nextPRF    []byte
	authPRF    []byte // if non-nil, overrides returned PRF on Authenticate
	storedCred []byte
	storedSalt []byte
	storedPRF  []byte
	regCalls   int
	authCalls  int
	onRegister func(context.Context)
	onAuth     func(context.Context)
	box        *box
	storage    *storage
}

func newFakeDeviceUnlock(s *storage) *fakeDeviceUnlock {
	return &fakeDeviceUnlock{
		available:  true,
		nextCredID: []byte("cred-1"),
		nextSalt:   bytes.Repeat([]byte{0x11}, 32),
		nextPRF:    bytes.Repeat([]byte{0x22}, 32),
		storage:    s,
	}
}

func (f *fakeDeviceUnlock) withBox(b *box) *fakeDeviceUnlock {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.box = b
	return f
}

func (f *fakeDeviceUnlock) clearWrap() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.storedCred, f.storedSalt, f.storedPRF = nil, nil, nil
}

func (f *fakeDeviceUnlock) Available(context.Context) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.available
}

func (f *fakeDeviceUnlock) Registered() ([]byte, []byte, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.storedCred) == 0 || len(f.storedSalt) == 0 {
		return nil, nil, false
	}
	return slices.Clone(f.storedCred), slices.Clone(f.storedSalt), true
}

func (f *fakeDeviceUnlock) Register(ctx context.Context) ([]byte, []byte, []byte, error) {
	f.mu.Lock()
	f.regCalls++
	hook := f.onRegister
	f.mu.Unlock()
	if hook != nil {
		hook(ctx)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.regErr != nil {
		return nil, nil, nil, f.regErr
	}
	return slices.Clone(f.nextCredID), slices.Clone(f.nextSalt), slices.Clone(f.nextPRF), nil
}

func (f *fakeDeviceUnlock) Authenticate(ctx context.Context, credID, prfSalt []byte) ([]byte, error) {
	f.mu.Lock()
	f.authCalls++
	hook := f.onAuth
	f.mu.Unlock()
	if hook != nil {
		hook(ctx)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.authErr != nil {
		return nil, f.authErr
	}
	if !bytes.Equal(credID, f.storedCred) || !bytes.Equal(prfSalt, f.storedSalt) {
		return nil, errors.New("unknown credential")
	}
	if len(f.authPRF) > 0 {
		return slices.Clone(f.authPRF), nil
	}
	return slices.Clone(f.storedPRF), nil
}

func (f *fakeDeviceUnlock) Store(_ context.Context, credID, prfSalt, prf32 []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.storeErr != nil {
		return f.storeErr
	}
	f.storedCred = slices.Clone(credID)
	f.storedSalt = slices.Clone(prfSalt)
	f.storedPRF = slices.Clone(prf32)
	return nil
}

func (f *fakeDeviceUnlock) Remove(context.Context) error {
	f.mu.Lock()
	err := f.removeErr
	f.mu.Unlock()
	if err != nil {
		return err
	}
	f.clearWrap()
	return nil
}

func (f *fakeDeviceUnlock) Unlock(_ context.Context, credID, prf32 []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.storedCred) == 0 || !bytes.Equal(credID, f.storedCred) || !bytes.Equal(prf32, f.storedPRF) {
		return lock.ErrWrong
	}
	f.box.open = true
	return nil
}

// passkeyBox mirrors atrest.KeyService clearing passkey wraps when passcode changes or lock is disabled.
type passkeyBox struct {
	*box
	dev *fakeDeviceUnlock
}

func (p *passkeyBox) Set(ctx context.Context, passcode string) error {
	if err := p.box.Set(ctx, passcode); err != nil {
		return err
	}
	p.dev.clearWrap()
	return nil
}

func startWithDevice(t *testing.T, s *storage, dev *fakeDeviceUnlock) *window {
	t.Helper()
	b := &box{storage: s, open: s.passcode == "", at: s.changed}
	if dev != nil {
		dev.withBox(b)
	}
	var vault lock.Vault = b
	if dev != nil {
		vault = &passkeyBox{box: b, dev: dev}
	}
	w := &window{T: t, box: b, now: time.Date(2026, 5, 4, 8, 0, 0, 0, time.UTC)}
	app, err := appstate.New(io.Discard, false)
	ok(t, err)
	t.Cleanup(func() { _ = app.Store().Close() })
	w.app = app
	w.place = keep.NewPlace(w.box, func(raw string) (string, error) { return w.Undo(raw) })
	w.keeper = keep.New(w.place, keep.Options{After: func(time.Duration, func()) func() { return func() {} }})
	w.Lock = lock.New(lock.Options{
		Place: w.place, Keeper: w.keeper, Vault: vault, Cipher: plainly{}, Tries: w.box,
		DeviceUnlock: dev,
		Account: func(id string) (string, bool) {
			name, ok := map[string]string{"a": "Checking", "b": "Alimony"}[id]
			return name, ok
		},
		Copy:      func(_ context.Context, text string) error { w.copied = text; return nil },
		Syncing:   func() bool { return w.syncing },
		StopSync:  func(context.Context) error { w.syncing = false; return nil },
		Observers: []kernel.Observer{observer(func(r kernel.Receipt) { w.done = append(w.done, r.Command) })},
		Tell:      func(locked bool) { w.told = append(w.told, locked) },
		Now:       func() time.Time { return w.now },
		Salt:      func() (string, error) { return "salt", nil },
	})
	w.place.WithKey(w.Lock)
	_, _ = w.keeper.Open(t.Context(), device.New(app, device.Options{Drawer: w.place, Observers: []kernel.Observer{w.keeper}}))
	return w
}

func TestDeviceUnlockLifecycleAndColdBoot(t *testing.T) {
	s := empty()
	dev := newFakeDeviceUnlock(s)
	w := startWithDevice(t, s, dev)

	// Without App Lock, device unlock is off and refused with ProblemNoLock.
	if st := w.status(); st.CanDeviceUnlock || st.DeviceUnlock {
		t.Fatalf("without lock: %+v", st)
	}
	refused(t, w.SetDeviceUnlock(t.Context(), true), "", settings.ProblemNoLock)

	// Turn App Lock on and save an event + a bank sign-in.
	w.add("rent")
	ok(t, w.set("", first))
	ok(t, w.SaveSignIn(t.Context(), settings.SignInOfDraft{AccountID: "a", User: "kim", Password: "secret"}))

	st := w.status()
	if !st.CanDeviceUnlock || st.DeviceUnlock {
		t.Fatalf("lock on before enabling device unlock: %+v", st)
	}
	if w.CanDeviceUnlock(t.Context()) {
		t.Fatal("CanDeviceUnlock true before registering passkey")
	}

	// Cancelled registration leaves passcode intact and refuses with ProblemDeviceUnlock.
	dev.regErr = errors.New("cancelled")
	refused(t, w.SetDeviceUnlock(t.Context(), true), "", settings.ProblemDeviceUnlock)
	dev.regErr = nil

	// Enable device unlock.
	ok(t, w.SetDeviceUnlock(t.Context(), true))
	st = w.status()
	if !st.CanDeviceUnlock || !st.DeviceUnlock {
		t.Fatalf("after enable: %+v", st)
	}
	// Stored vault must never contain plaintext passcode.
	if strings.Contains(s.values[saved.DeviceUnlockVaultKey], first) {
		t.Fatal("passcode stored in plaintext in device unlock vault")
	}
	if s.values[saved.DeviceUnlockKey] == "" || s.values[saved.DeviceUnlockSaltKey] == "" || s.values[saved.DeviceUnlockVaultKey] == "" {
		t.Fatalf("missing webauthn keys in storage: %v", s.values)
	}

	// Same-page lock and unlock with device.
	ok(t, w.LockNow(t.Context()))
	if !w.Locked() || !w.CanDeviceUnlock(t.Context()) {
		t.Fatalf("after LockNow: locked=%v can=%v", w.Locked(), w.CanDeviceUnlock(t.Context()))
	}
	// Cancelled auth stays locked; passcode still works as fallback if needed.
	dev.authErr = errors.New("user cancelled")
	refused(t, w.UnlockWithDevice(t.Context()), "", settings.ProblemDeviceUnlock)
	if !w.Locked() {
		t.Fatal("unlocked despite cancelled authenticator")
	}
	dev.authErr = nil

	ok(t, w.UnlockWithDevice(t.Context()))
	if w.Locked() {
		t.Fatal("still locked after UnlockWithDevice")
	}
	w.shows("rent")
	// Sign-ins must remain readable because UnlockWithDevice recovered the passcode.
	si, err := w.SignInOf(t.Context(), "a")
	ok(t, err)
	if si.User != "kim" || !si.HasPassword {
		t.Fatalf("sign-in after same-page device unlock: %+v", si)
	}

	// Cold-boot / post-reload window on the same storage.
	ok(t, w.LockNow(t.Context()))
	cold := startWithDevice(t, s, dev)
	if !cold.Locked() || !cold.CanDeviceUnlock(t.Context()) {
		t.Fatalf("cold boot: locked=%v can=%v", cold.Locked(), cold.CanDeviceUnlock(t.Context()))
	}
	// Wrong PRF fails with ProblemDeviceUnlock and keeps storage locked.
	dev.authPRF = bytes.Repeat([]byte{0x99}, 32)
	refused(t, cold.UnlockWithDevice(t.Context()), "", settings.ProblemDeviceUnlock)
	if !cold.Locked() || !cold.box.Locked() {
		t.Fatal("wrong PRF left storage unlocked")
	}
	dev.authPRF = nil

	ok(t, cold.UnlockWithDevice(t.Context()))
	if cold.Locked() {
		t.Fatal("cold boot still locked after UnlockWithDevice")
	}
	cold.shows("rent")
	si, err = cold.SignInOf(t.Context(), "a")
	ok(t, err)
	if si.User != "kim" || !si.HasPassword {
		t.Fatalf("sign-in after cold-boot device unlock: %+v", si)
	}
	// Saving a new sign-in also works without re-entering passcode.
	ok(t, cold.SaveSignIn(t.Context(), settings.SignInOfDraft{AccountID: "b", User: "sam", Password: "pw2"}))

	// Turning device unlock off works even if authenticator later becomes unavailable.
	dev.available = false
	ok(t, cold.SetDeviceUnlock(t.Context(), false))
	st = cold.status()
	if st.DeviceUnlock || st.CanDeviceUnlock {
		t.Fatalf("after disable: %+v", st)
	}
	for _, k := range []string{saved.DeviceUnlockKey, saved.DeviceUnlockSaltKey, saved.DeviceUnlockVaultKey} {
		if s.values[k] != "" {
			t.Errorf("%s not cleared: %q", k, s.values[k])
		}
	}
	if _, _, reg := dev.Registered(); reg {
		t.Error("passkey wrap still registered after disable")
	}
}

func TestDeviceUnlockCorruptVaultRelocksAndFallsBackToPasscode(t *testing.T) {
	s := empty()
	dev := newFakeDeviceUnlock(s)
	w := startWithDevice(t, s, dev)
	w.add("groceries")
	ok(t, w.set("", first))
	ok(t, w.SetDeviceUnlock(t.Context(), true))
	ok(t, w.LockNow(t.Context()))

	// Corrupt the wrapped passcode vault on disk.
	s.values[saved.DeviceUnlockVaultKey] = `{"v":1,"iv":"AAAA","cipher":"BBBB"}`
	cold := startWithDevice(t, s, dev)
	refused(t, cold.UnlockWithDevice(t.Context()), "", settings.ProblemDeviceUnlock)
	if !cold.Locked() || !cold.box.Locked() {
		t.Fatal("corrupt vault left storage unlocked")
	}
	// Passcode fallback still opens the household cleanly.
	ok(t, cold.Unlock(t.Context(), first))
	if cold.Locked() {
		t.Fatal("passcode fallback failed after corrupt vault")
	}
	cold.shows("groceries")
}

func TestPasscodeChangeAndRemoveClearDeviceUnlock(t *testing.T) {
	s := empty()
	dev := newFakeDeviceUnlock(s)
	w := startWithDevice(t, s, dev)
	ok(t, w.set("", first))
	ok(t, w.SetDeviceUnlock(t.Context(), true))

	// Changing the passcode clears both the keyring passkey wrap and the 3 storage keys.
	ok(t, w.set(first, second))
	if st := w.status(); st.DeviceUnlock {
		t.Fatalf("DeviceUnlock still on after passcode change: %+v", st)
	}
	if _, _, reg := dev.Registered(); reg {
		t.Fatal("passkey wrap survived passcode change")
	}

	// Re-enabling under the new passcode works; removing the lock clears it again.
	ok(t, w.SetDeviceUnlock(t.Context(), true))
	ok(t, w.RemoveLock(t.Context(), second))
	if _, _, reg := dev.Registered(); reg {
		t.Fatal("passkey wrap survived RemoveLock")
	}
	for _, k := range []string{saved.DeviceUnlockKey, saved.DeviceUnlockSaltKey, saved.DeviceUnlockVaultKey} {
		if s.values[k] != "" {
			t.Errorf("%s survived RemoveLock: %q", k, s.values[k])
		}
	}
}

func TestPromptDoesNotBlockPasscodeOrStartSecondPrompt(t *testing.T) {
	s := empty()
	dev := newFakeDeviceUnlock(s)
	w := startWithDevice(t, s, dev)
	w.add("rent")
	ok(t, w.set("", first))
	ok(t, w.SetDeviceUnlock(t.Context(), true))
	ok(t, w.LockNow(t.Context()))

	// Hang the browser's authentication prompt indefinitely.
	dev.mu.Lock()
	authBefore := dev.authCalls
	dev.mu.Unlock()
	authEntered := make(chan struct{})
	releaseAuth := make(chan struct{})
	dev.onAuth = func(context.Context) {
		close(authEntered)
		<-releaseAuth
	}
	authDone := make(chan error, 1)
	go func() { authDone <- w.UnlockWithDevice(t.Context()) }()
	<-authEntered

	// A second click must not start another prompt.
	refused(t, w.UnlockWithDevice(t.Context()), "", settings.ProblemDeviceUnlock)
	dev.mu.Lock()
	calls := dev.authCalls
	dev.mu.Unlock()
	if calls != authBefore+1 {
		t.Fatalf("authCalls = %d, want %d", calls, authBefore+1)
	}

	// Passcode unlock still opens immediately while the prompt is ignored.
	ok(t, w.Unlock(t.Context(), first))
	if w.Locked() {
		t.Fatal("passcode unlock did not open while prompt was hanging")
	}
	w.shows("rent")

	// When the late prompt eventually returns, it sees CashFlux is already open and does nothing.
	close(releaseAuth)
	ok(t, <-authDone)
	dev.onAuth = nil

	// Same for SetDeviceUnlock: a hanging registration prompt must not start a second prompt
	// and must not block LockNow or store anything after state has changed.
	ok(t, w.SetDeviceUnlock(t.Context(), false))
	dev.mu.Lock()
	regBefore := dev.regCalls
	dev.mu.Unlock()
	regEntered := make(chan struct{})
	releaseReg := make(chan struct{})
	dev.onRegister = func(context.Context) {
		close(regEntered)
		<-releaseReg
	}
	regDone := make(chan error, 1)
	go func() { regDone <- w.SetDeviceUnlock(t.Context(), true) }()
	<-regEntered

	refused(t, w.SetDeviceUnlock(t.Context(), true), "", settings.ProblemDeviceUnlock)
	dev.mu.Lock()
	regCalls := dev.regCalls
	dev.mu.Unlock()
	if regCalls != regBefore+1 {
		t.Fatalf("regCalls = %d, want %d", regCalls, regBefore+1)
	}
	// Locking and reading status while the registration prompt is open both succeed immediately.
	if st := w.status(); !st.On || st.DeviceUnlock {
		t.Fatalf("status while registering: %+v", st)
	}
	ok(t, w.LockNow(t.Context()))
	close(releaseReg)
	refused(t, <-regDone, "", settings.ProblemDeviceUnlock)
	if _, _, reg := dev.Registered(); reg {
		t.Fatal("late registration stored a passkey wrap after LockNow")
	}
	for _, k := range []string{saved.DeviceUnlockKey, saved.DeviceUnlockSaltKey, saved.DeviceUnlockVaultKey} {
		if s.values[k] != "" {
			t.Errorf("late registration wrote %s = %q", k, s.values[k])
		}
	}
}

type failingTryKeeper struct {
	lock.Keeper
	tryErr error
}

func (k *failingTryKeeper) Try(ctx context.Context) error {
	if k.tryErr != nil {
		return k.tryErr
	}
	return k.Keeper.Try(ctx)
}

func TestUnlockWithDeviceClearsTriesOnlyAfterKeeperTrySucceeds(t *testing.T) {
	s := empty()
	dev := newFakeDeviceUnlock(s)
	w := startWithDevice(t, s, dev)
	ok(t, w.set("", first))
	ok(t, w.SetDeviceUnlock(t.Context(), true))
	ok(t, w.LockNow(t.Context()))

	// Build a window whose Keeper.Try fails with keep.ErrPasscode.
	b := &box{storage: s, open: false, at: s.changed}
	dev.withBox(b)
	app, err := appstate.New(io.Discard, false)
	ok(t, err)
	t.Cleanup(func() { _ = app.Store().Close() })
	var l *lock.Lock
	place := keep.NewPlace(b, func(raw string) (string, error) { return l.Undo(raw) })
	realKeeper := keep.New(place, keep.Options{After: func(time.Duration, func()) func() { return func() {} }})
	fk := &failingTryKeeper{Keeper: realKeeper, tryErr: keep.ErrPasscode}
	l = lock.New(lock.Options{
		Place: place, Keeper: fk, Vault: &passkeyBox{box: b, dev: dev}, Cipher: plainly{}, Tries: b,
		DeviceUnlock: dev,
		Account:      func(string) (string, bool) { return "", false },
		Now:          func() time.Time { return w.now },
		Salt:         func() (string, error) { return "salt", nil },
	})
	place.WithKey(l)
	_, _ = realKeeper.Open(t.Context(), device.New(app, device.Options{Drawer: place, Observers: []kernel.Observer{realKeeper}}))

	// Record a wrong passcode try first.
	refused(t, l.Unlock(t.Context(), "wrong passcode"), "passcode", settings.ProblemPasscode)
	if s.tries == "" {
		t.Fatal("expected wrong try to be recorded")
	}

	// Device unlock fails when Keeper.Try rejects with ErrPasscode: tries must NOT be cleared.
	refused(t, l.UnlockWithDevice(t.Context()), "", settings.ProblemDeviceUnlock)
	if !l.Locked() || !b.Locked() {
		t.Fatal("failed Keeper.Try left lock or storage open")
	}
	if s.tries == "" {
		t.Fatal("wrong-passcode tries were cleared despite Keeper.Try failure")
	}

	// Once Keeper.Try succeeds, tries are cleared.
	fk.tryErr = nil
	ok(t, l.UnlockWithDevice(t.Context()))
	if l.Locked() {
		t.Fatal("still locked after succeeding Keeper.Try")
	}
	if s.tries != "" {
		t.Fatalf("wrong-passcode tries not cleared after successful unlock: %q", s.tries)
	}
}

func TestLegacyAppPasskeyShowsOffAndCanBeReenabled(t *testing.T) {
	s := empty()
	dev := newFakeDeviceUnlock(s)
	w := startWithDevice(t, s, dev)
	w.add("legacy-event")
	ok(t, w.set("", first))
	ok(t, w.LockNow(t.Context()))

	// Simulate a household that set up passkeys in today's app: the three cashflux:webauthn-*
	// records exist in storage, but there is no WrapPasskey on the storage keyring.
	s.values[saved.DeviceUnlockKey] = "bGVnYWN5LWNyZWQ="
	s.values[saved.DeviceUnlockSaltKey] = "bGVnYWN5LXNhbHQ="
	s.values[saved.DeviceUnlockVaultKey] = `{"v":1,"iv":"legacy","cipher":"legacy"}`

	cold := startWithDevice(t, s, dev)
	if cold.CanDeviceUnlock(t.Context()) {
		t.Fatal("CanDeviceUnlock true for legacy-only records without keyring wrap")
	}
	// Passcode opens normally.
	ok(t, cold.Unlock(t.Context(), first))
	cold.shows("legacy-event")

	// Settings shows device unlock as off (while available to enable).
	st := cold.status()
	if st.DeviceUnlock || !st.CanDeviceUnlock {
		t.Fatalf("legacy passkey status = %+v, want DeviceUnlock=false CanDeviceUnlock=true", st)
	}

	// Switching device unlock on again replaces the legacy records cleanly and works after lock.
	ok(t, cold.SetDeviceUnlock(t.Context(), true))
	st = cold.status()
	if !st.DeviceUnlock || !st.CanDeviceUnlock {
		t.Fatalf("after re-enabling legacy passkey: %+v", st)
	}
	ok(t, cold.LockNow(t.Context()))
	reopened := startWithDevice(t, s, dev)
	if !reopened.CanDeviceUnlock(t.Context()) {
		t.Fatal("CanDeviceUnlock false after re-enabling legacy passkey")
	}
	ok(t, reopened.UnlockWithDevice(t.Context()))
	reopened.shows("legacy-event")
}

func TestDisableDeviceUnlockRemovesKeyringWrapFirst(t *testing.T) {
	s := empty()
	dev := newFakeDeviceUnlock(s)
	w := startWithDevice(t, s, dev)
	ok(t, w.set("", first))
	ok(t, w.SetDeviceUnlock(t.Context(), true))

	// If Remove fails, the Place records stay intact so nothing is half-deleted.
	dev.removeErr = errDevice
	if err := w.SetDeviceUnlock(t.Context(), false); !errors.Is(err, errDevice) {
		t.Fatalf("Remove failure: got %v, want %v", err, errDevice)
	}
	if st := w.status(); !st.DeviceUnlock {
		t.Fatalf("after failed Remove: %+v", st)
	}
	if s.values[saved.DeviceUnlockVaultKey] == "" {
		t.Fatal("failed Remove cleared Place records")
	}
	dev.removeErr = nil

	// If Remove succeeds and Place.Set fails, both CanDeviceUnlock and LockStatus.DeviceUnlock fail closed (false).
	s.fails = errDevice
	if err := w.SetDeviceUnlock(t.Context(), false); !errors.Is(err, errDevice) {
		t.Fatalf("Place.Set failure: got %v, want %v", err, errDevice)
	}
	s.fails = nil
	if st := w.status(); st.DeviceUnlock {
		t.Fatalf("after Remove succeeded and Place.Set failed: %+v", st)
	}
	if w.CanDeviceUnlock(t.Context()) {
		t.Fatal("CanDeviceUnlock true after Remove succeeded")
	}
	// Re-enabling overwrites the stale Place records cleanly.
	ok(t, w.SetDeviceUnlock(t.Context(), true))
	if st := w.status(); !st.DeviceUnlock {
		t.Fatalf("after re-enable: %+v", st)
	}
}
