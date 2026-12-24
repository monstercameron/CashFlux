// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"bytes"
	"context"
	"errors"
	"sync/atomic"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/applock"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

func lockReloadFixture(t *testing.T) {
	t.Helper()
	oldApp := appstate.Default
	oldTimeout := lockSaveTimeout
	oldReload := lockReload
	oldTrigger := lockTrigger
	oldUnsaved := lockLeftUnsaved
	oldIdle := onAutosaveIdle
	oldSuspended := suspendAutosave
	oldSyncPaused := syncApplyPaused
	oldLockIncoming := lockIncomingPaused
	oldClosing := appLockClosing
	oldHydrated, oldHadLocal, oldPending := hydrationSucceeded, hadLocalDataset, pendingEnvelopeRaw
	oldQuarantined, oldQuarantinePending := datasetQuarantined, quarantinePending
	t.Cleanup(func() {
		appstate.Default = oldApp
		lockSaveTimeout = oldTimeout
		lockReload = oldReload
		lockTrigger = oldTrigger
		lockLeftUnsaved = oldUnsaved
		onAutosaveIdle = oldIdle
		suspendAutosave = oldSuspended
		syncApplyPaused = oldSyncPaused
		lockIncomingPaused = oldLockIncoming
		appLockClosing = oldClosing
		hydrationSucceeded, hadLocalDataset, pendingEnvelopeRaw = oldHydrated, oldHadLocal, oldPending
		datasetQuarantined, quarantinePending = oldQuarantined, oldQuarantinePending
		dirtyFormsMu.Lock()
		clear(dirtyForms)
		dirtyFormsMu.Unlock()
	})
	suspendAutosave = false
	syncApplyPaused = false
	lockIncomingPaused = false
	lockLeftUnsaved = false
	appLockClosing = false
	hydrationSucceeded = true
	hadLocalDataset = true
	pendingEnvelopeRaw = ""
	datasetQuarantined = false
	quarantinePending = false
	dirtyFormsMu.Lock()
	clear(dirtyForms)
	dirtyFormsMu.Unlock()
}

// Locking after an idle window fires only when the lock is active and the gate is not open yet.
func TestAutoLockIfIdle(t *testing.T) {
	lockReloadFixture(t)
	enc31FakeDocument(t)
	doc := js.Global().Get("document")
	var fired atomic.Int32
	lockTrigger = func() { fired.Add(1) }

	active := applock.Config{}.WithPasscode("blue kite 7", "salt", 5, "")
	if autoLockIfIdle(doc, applock.Config{}, 10) {
		t.Error("locked with no lock configured")
	}
	paused := active
	paused.Suspended = true
	if autoLockIfIdle(doc, paused, 10) {
		t.Error("locked while paused")
	}
	if autoLockIfIdle(doc, active, 4) {
		t.Error("locked before idle window")
	}
	if fired.Load() != 0 {
		t.Fatalf("fired = %d, want 0", fired.Load())
	}
	if !autoLockIfIdle(doc, active, 5) || fired.Load() != 1 {
		t.Fatalf("idle lock did not fire: fired=%d", fired.Load())
	}
	gate := doc.Call("createElement", "div")
	gate.Set("id", appLockGateID)
	gate.Get("style").Set("display", "grid")
	doc.Get("body").Call("appendChild", gate)
	if autoLockIfIdle(doc, active, 10) || fired.Load() != 1 {
		t.Fatalf("fired again while gate visible: fired=%d", fired.Load())
	}
}

// Locking waits for a just-made edit to finish saving and for any in-flight autosave to settle.
func TestSaveBeforeLockWaitsForEditAndIdleAndHandlesFailure(t *testing.T) {
	lockReloadFixture(t)
	app, err := appstate.New(&bytes.Buffer{}, false)
	if err != nil {
		t.Fatal(err)
	}
	appstate.Default = app
	if err := app.PutAccount(domain.Account{
		ID: "acct-1", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset,
		Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		OpeningBalance: money.New(1000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}

	var saved atomic.Bool
	var idleDone atomic.Bool
	onAutosaveIdle = func(fn func()) {
		go func() {
			time.Sleep(15 * time.Millisecond)
			idleDone.Store(true)
			fn()
		}()
	}
	app.SetDurableWriter(func(rev uint64, done func(appstate.DurableResult)) {
		go func() {
			time.Sleep(15 * time.Millisecond)
			saved.Store(true)
			done(appstate.DurableResult{Revision: rev})
		}()
	})

	done := make(chan error, 1)
	saveBeforeLock(func(err error) { done <- err })
	if err := <-done; err != nil {
		t.Fatalf("saveBeforeLock failed: %v", err)
	}
	if !saved.Load() || !idleDone.Load() {
		t.Fatalf("saved=%v idleDone=%v, want true/true", saved.Load(), idleDone.Load())
	}

	// Failing save reports error so lock stays over the page instead of reloading.
	onAutosaveIdle = nil
	app.SetDurableWriter(func(rev uint64, done func(appstate.DurableResult)) {
		done(appstate.DurableResult{Revision: rev, Err: errors.New("disk full")})
	})
	saveBeforeLock(func(err error) { done <- err })
	if err := <-done; err == nil {
		t.Fatal("expected error from failing saveBeforeLock")
	}

	// Stalled save times out at lockSaveTimeout instead of hanging lock.
	lockSaveTimeout = 30 * time.Millisecond
	app.SetDurableWriter(func(uint64, func(appstate.DurableResult)) {})
	saveBeforeLock(func(err error) { done <- err })
	if err := <-done; err == nil {
		t.Fatal("expected timeout error from stalled saveBeforeLock")
	}
}

// A dirty open form prevents reload so typed work is never lost silently on lock.
func TestDirtyFormTrackingPreventsSilentLoss(t *testing.T) {
	lockReloadFixture(t)
	if hasDirtyForm() {
		t.Fatal("expected no dirty forms initially")
	}
	setFormDirty("txn-edit", true)
	if !hasDirtyForm() {
		t.Fatal("expected dirty form after edit")
	}
	setFormDirty("budget-add", true)
	setFormDirty("txn-edit", false)
	if !hasDirtyForm() {
		t.Fatal("expected remaining dirty budget-add form")
	}
	setFormDirty("budget-add", false)
	if hasDirtyForm() {
		t.Fatal("expected clean state after all forms closed")
	}
}

// With no lock configured, showAppLockGate leaves sync, autosave, and page untouched.
func TestShowAppLockGateNoOpWhenNoLockSet(t *testing.T) {
	lockReloadFixture(t)
	enc31FakeDocument(t)
	reloaded := false
	lockReload = func() { reloaded = true }
	showAppLockGate()
	if reloaded || appLockClosing || suspendAutosave || syncApplyPaused || lockIncomingPaused {
		t.Fatalf("no-lock gate mutated state: reloaded=%v closing=%v suspend=%v syncPaused=%v lockIncoming=%v",
			reloaded, appLockClosing, suspendAutosave, syncApplyPaused, lockIncomingPaused)
	}
}

// When locking finishes cleanly after a durable save, sync watches stop, saving runs,
// and the page reloads; when saving fails or a form is dirty, the gate stays over the
// page with the unsaved notice.
func TestShowAppLockGateReloadsWhenCleanAndStaysWhenUnsaved(t *testing.T) {
	if !js.Global().Get("process").Truthy() {
		t.Skip("isolated Node IndexedDB fixture only")
	}
	lockReloadFixture(t)
	enc31FakeDocument(t)
	state := browserstore.SecureKeyState()
	if state == nil {
		t.Skip("requires initialized browserstore fixture (run with TestENC31ProtectedBootAndAppLockLifecycle)")
	}
	const testPass = "applock-reload-passcode"
	if !state.AppLock {
		cfg := applock.Config{}.WithPasscode(testPass, "applock-reload-salt", 5, "")
		if err := runSecureLockTransition(testPass, cfg, false); err != nil {
			t.Fatalf("enable App Lock for test: %v", err)
		}
		activePasscode = testPass
		t.Cleanup(func() {
			_ = enc31Wait(t, func(done func(error)) { unlockProtectedSession(testPass, false, done) })
			_ = runSecureLockTransition("", applock.Config{}, true)
		})
	}

	app, err := appstate.New(&bytes.Buffer{}, false)
	if err != nil {
		t.Fatal(err)
	}
	appstate.Default = app
	app.SetDurableWriter(func(rev uint64, done func(appstate.DurableResult)) {
		if datasetPersistencePaused() {
			done(appstate.DurableResult{Revision: rev, Err: errors.New("saving is paused")})
			return
		}
		if syncApplyPaused {
			done(appstate.DurableResult{Revision: rev, Err: errors.New("syncApplyPaused must stay false")})
			return
		}
		if !lockIncomingPaused {
			done(appstate.DurableResult{Revision: rev, Err: errors.New("lockIncomingPaused must be true")})
			return
		}
		// Verify incoming remote sync paths are paused while local save proceeds.
		adapter := v2LocalDatasetAdapter{}
		if err := adapter.ApplyRemoteChanges([]store.RecordChange{{Table: "accounts", ID: "a1"}}, nil); !errors.Is(err, syncengine.ErrLocalWaiting) {
			done(appstate.DurableResult{Revision: rev, Err: errors.New("ApplyRemoteChanges was not paused during lock")})
			return
		}
		if err := adapter.ApplyRemoteSnapshot([]byte(`{}`)); !errors.Is(err, syncengine.ErrLocalWaiting) {
			done(appstate.DurableResult{Revision: rev, Err: errors.New("ApplyRemoteSnapshot was not paused during lock")})
			return
		}
		if _, err := importRemoteDataset(app, []byte(`{}`)); !errors.Is(err, syncengine.ErrLocalWaiting) {
			done(appstate.DurableResult{Revision: rev, Err: errors.New("importRemoteDataset was not paused during lock")})
			return
		}
		pullInFlight = false
		pullActiveWorkspaceFromBackend(true)
		if pullInFlight {
			done(appstate.DurableResult{Revision: rev, Err: errors.New("pullActiveWorkspaceFromBackend was not paused during lock")})
			return
		}
		done(appstate.DurableResult{Revision: rev})
	})

	ctx, cancel := context.WithCancel(context.Background())
	watchMu.Lock()
	watchCancel = cancel
	watchMu.Unlock()

	var reloads atomic.Int32
	lockReload = func() { reloads.Add(1) }
	doc := js.Global().Get("document")
	wait := func() {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for appLockClosing && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if appLockClosing {
			t.Fatal("showAppLockGate did not settle")
		}
	}
	assertFinishingGate := func() {
		t.Helper()
		gate := doc.Call("getElementById", appLockGateID)
		if !gate.Truthy() {
			t.Fatal("expected finishing gate covering the page immediately when lock begins")
		}
		if gate.Get("attrs").Get("aria-busy").String() != "true" {
			t.Fatalf("finishing gate aria-busy = %q, want true", gate.Get("attrs").Get("aria-busy").String())
		}
		title := doc.Call("getElementById", "cf-protected-title")
		if !title.Truthy() || title.Get("textContent").String() != protectedGateText("enc31.finishingTitle") {
			t.Fatalf("finishing gate title = %q, want %q", title.Get("textContent").String(), protectedGateText("enc31.finishingTitle"))
		}
		if !doc.Call("getElementById", "app").Get("inert").Bool() {
			t.Fatal("expected #app to be inert immediately when lock begins")
		}
		if !lockIncomingPaused || syncApplyPaused {
			t.Fatalf("lockIncomingPaused=%v syncApplyPaused=%v, want true/false", lockIncomingPaused, syncApplyPaused)
		}
	}

	showAppLockGate()
	assertFinishingGate()
	wait()
	if reloads.Load() != 1 || lockLeftUnsaved {
		t.Fatalf("clean lock: reloads=%d unsaved=%v, want 1/false", reloads.Load(), lockLeftUnsaved)
	}
	if ctx.Err() == nil {
		t.Fatalf("incoming sync not stopped on lock: watchErr=%v", ctx.Err())
	}
	if syncApplyPaused {
		t.Fatal("syncApplyPaused must stay false while locking finishes saving")
	}

	// Unlock before testing dirty-form hold so autosave is active and only the dirty form holds reload.
	if err := enc31Wait(t, func(done func(error)) { unlockProtectedSession(testPass, false, done) }); err != nil {
		t.Fatalf("unlock between cases: %v", err)
	}
	suspendAutosave = false
	lockIncomingPaused = false
	if old := doc.Call("getElementById", appLockGateID); old.Truthy() {
		old.Call("remove")
	}
	setFormDirty("txn-edit", true)
	showAppLockGate()
	assertFinishingGate()
	wait()
	if reloads.Load() != 1 || !lockLeftUnsaved {
		t.Fatalf("dirty lock: reloads=%d unsaved=%v, want 1/true", reloads.Load(), lockLeftUnsaved)
	}
	msg := doc.Call("getElementById", "cf-applock-msg")
	if !msg.Truthy() || msg.Get("textContent").String() != protectedGateText("enc31.unsaved") {
		t.Fatalf("expected unsaved notice on gate, got %v", msg)
	}

	// Unlocking after an unsaved lock clears lockLeftUnsaved/lockIncomingPaused and retries saving.
	var retriedAfterClear atomic.Bool
	uistate.CapturePersistNow(func() {
		if !suspendAutosave && !lockIncomingPaused && !lockLeftUnsaved {
			retriedAfterClear.Store(true)
		}
	})
	t.Cleanup(func() { uistate.CapturePersistNow(nil) })
	doc.Call("getElementById", "cf-applock-input").Set("value", testPass)
	doc.Call("getElementById", "cf-protected-unlock").Call("click")
	deadline := time.Now().Add(15 * time.Second)
	for (appLockActive() || !retriedAfterClear.Load()) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if appLockActive() {
		t.Fatal("unlock after unsaved lock did not dismiss the gate")
	}
	if !retriedAfterClear.Load() {
		t.Fatal("unlock after unsaved lock did not trigger RequestPersist retry after clearing lock flags")
	}

	// Failing durable save also holds the gate over the page with the unsaved notice.
	setFormDirty("txn-edit", false)
	app.SetDurableWriter(func(rev uint64, done func(appstate.DurableResult)) {
		done(appstate.DurableResult{Revision: rev, Err: errors.New("write failed")})
	})
	showAppLockGate()
	assertFinishingGate()
	wait()
	if reloads.Load() != 1 || !lockLeftUnsaved {
		t.Fatalf("failed-save lock: reloads=%d unsaved=%v, want 1/true", reloads.Load(), lockLeftUnsaved)
	}
	msg = doc.Call("getElementById", "cf-applock-msg")
	if !msg.Truthy() || msg.Get("textContent").String() != protectedGateText("enc31.unsaved") {
		t.Fatalf("expected unsaved notice on failed-save gate, got %v", msg)
	}

	// Clean up notice branch directly.
	showProtectedStorageGate(atrest.ErrLocked, func() { suspendAutosave = false })
}
