// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"errors"
	"log/slog"
	"strconv"
	"sync"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/applock"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/keyring"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

const appLockGateID = "cf-applock-gate"
const smartQuoteCode = "SMART-QUOTE"

var errProtectedStorageUnavailable = errors.New("protected storage is unavailable")
var errLegacyDatasetLocked = errors.New("legacy dataset requires its original passcode")
var appLockClosing bool
var lockIncomingPaused bool
var protectedGateCallbacks []js.Func
var errPendingLockTransition = errors.New("an App Lock change needs to finish")

// Test seams and unsaved-form tracking for lock-time save-then-reload (#838).
var (
	lockSaveTimeout = workspaceWaitTimeout
	lockReload      = reloadPage
	lockTrigger     = showAppLockGate
	lockLeftUnsaved bool
	dirtyForms      = map[string]bool{}
	dirtyFormsMu    sync.Mutex
)

func setFormDirty(name string, dirty bool) {
	dirtyFormsMu.Lock()
	defer dirtyFormsMu.Unlock()
	if dirty {
		dirtyForms[name] = true
		return
	}
	delete(dirtyForms, name)
}

func hasDirtyForm() bool {
	dirtyFormsMu.Lock()
	defer dirtyFormsMu.Unlock()
	return len(dirtyForms) > 0
}

// saveBeforeLock waits for any pending or just-made edit to reach durable storage
// before locking, bounded by lockSaveTimeout so a stalled save never blocks lock.
func saveBeforeLock(done func(error)) {
	var once sync.Once
	var timer *time.Timer
	finish := func(err error) {
		once.Do(func() {
			if timer != nil {
				timer.Stop()
			}
			done(err)
		})
	}
	app := appstate.Default
	if app == nil {
		finish(nil)
		return
	}
	if datasetPersistencePaused() {
		finish(errors.New("saving is paused"))
		return
	}
	timer = time.AfterFunc(lockSaveTimeout, func() {
		finish(errors.New("save before lock did not finish in time"))
	})
	requestNoticeDurable(app, func(err error) {
		if err != nil {
			finish(err)
			return
		}
		if onAutosaveIdle != nil {
			onAutosaveIdle(func() { finish(nil) })
			return
		}
		finish(nil)
	})
}

// protectedGateText uses only the built-in English catalogue. uistate.T would
// initialize language preferences by reading protected records before unlock.
var protectedGateCatalog = i18n.DefaultBundle()

func protectedGateText(key string) string { return protectedGateCatalog.T(i18n.English, key) }

func appLockActive() bool {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		return appLockClosing
	}
	gate := doc.Call("getElementById", appLockGateID)
	return appLockClosing || gate.Truthy() && gate.Get("style").Get("display").String() != "none"
}

func setMuzakLocked(on bool) {
	if muzak := js.Global().Get("cashfluxMuzak"); muzak.Truthy() && muzak.Get("setLocked").Truthy() {
		muzak.Call("setLocked", on)
	}
}

func unlockGate(doc, gate js.Value) {
	setOverlayShown(gate, gate, false)
	if root := doc.Call("getElementById", "app"); root.Truthy() {
		root.Set("inert", false)
	}
	setMuzakLocked(false)
}

// showFinishingLockGate covers the page immediately when locking starts so the
// household is hidden while pending changes finish saving.
func showFinishingLockGate() {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		return
	}
	if old := doc.Call("getElementById", appLockGateID); old.Truthy() {
		old.Call("remove")
	}
	gate := doc.Call("createElement", "div")
	gate.Set("id", appLockGateID)
	gate.Call("setAttribute", "role", "dialog")
	gate.Call("setAttribute", "aria-modal", "true")
	gate.Call("setAttribute", "aria-busy", "true")
	gate.Call("setAttribute", "aria-labelledby", "cf-protected-title")
	gate.Get("style").Set("cssText", "position:fixed;inset:0;z-index:var(--z-lock, 9500);display:grid;place-items:center;background:var(--bg,#111);color:var(--text,#f4f4f5);padding:var(--space-4);")
	card := doc.Call("createElement", "div")
	card.Set("className", "card")
	card.Get("style").Set("cssText", "display:flex;flex-direction:column;gap:var(--space-3);width:min(90vw,400px);padding:var(--space-5);background:var(--bg-elev,#1a1a1d);border:1px solid var(--border,#444);border-radius:var(--radius-lg);box-shadow:var(--shadow-lg,0 20px 60px rgba(0,0,0,.45));")
	gate.Call("appendChild", card)
	brandRow := doc.Call("createElement", "div")
	brandRow.Get("style").Set("cssText", "display:flex;align-items:center;gap:var(--space-2);")
	brandMark := doc.Call("createElement", "span")
	brandMark.Set("className", "brand-mark")
	brandMark.Set("textContent", "C")
	brandName := doc.Call("createElement", "span")
	brandName.Get("style").Set("cssText", "font-weight:var(--font-weight-semibold);font-size:var(--font-size-lg);color:var(--text);")
	brandName.Set("textContent", protectedGateText("app.name"))
	brandRow.Call("appendChild", brandMark)
	brandRow.Call("appendChild", brandName)
	card.Call("appendChild", brandRow)
	add := func(tag, id, text string) js.Value {
		e := doc.Call("createElement", tag)
		e.Set("id", id)
		e.Set("textContent", text)
		card.Call("appendChild", e)
		return e
	}
	title := add("h1", "cf-protected-title", protectedGateText("enc31.finishingTitle"))
	title.Get("style").Set("cssText", "margin:0;font-size:var(--font-size-xl);font-weight:var(--font-weight-semibold);color:var(--text);")
	message := add("p", "cf-applock-msg", protectedGateText("enc31.finishing"))
	message.Get("style").Set("cssText", "margin:0;font-size:var(--font-size-sm);color:var(--text-dim);")
	message.Call("setAttribute", "role", "status")
	message.Call("setAttribute", "aria-live", "polite")
	progress := add("progress", "cf-protected-progress", "")
	progress.Call("setAttribute", "aria-label", protectedGateText("enc31.finishing"))
	progress.Get("style").Set("cssText", "display:block;width:100%;height:0.5rem;accent-color:var(--accent,#2e8b57);")
	doc.Get("body").Call("appendChild", gate)
	if root := doc.Call("getElementById", "app"); root.Truthy() {
		root.Set("inert", true)
	}
}

// showAppLockGate covers the page immediately, pauses incoming sync applies
// without pausing local saves, saves pending edits, locks the secure store,
// and reloads into the locked start when everything is saved and no form is
// dirty. If saving fails, times out, or an open form has unsaved typing, it
// stays locked over the page with a notice and retries saving after unlock.
func showAppLockGate() {
	if appLockClosing || appLockActive() {
		return
	}
	state := browserstore.SecureKeyState()
	if state == nil || !state.AppLock {
		return
	}
	appLockClosing = true
	lockIncomingPaused = true
	stopBackendWatch()
	rememberPasskeyForLock()
	setMuzakLocked(true)
	showFinishingLockGate()
	go func() {
		saveDone := make(chan error, 1)
		saveBeforeLock(func(err error) { saveDone <- err })
		saveErr := <-saveDone
		if saveErr != nil {
			slog.Warn("app lock: changes remain unsaved; staying locked over the page", "err", saveErr)
		}
		reload := applock.ShouldReloadOnLock(saveErr, hasDirtyForm())
		unsaved := !reload
		suspendAutosave = true
		// Finish writes already queued before LockSecureThen stops cache access.
		browserstore.Barrier()
		browserstore.LockSecureThen(func() {
			activePasscode = ""
			clearDatasetKeyCache()
			clearArtifactKeyCache()
			lockLeftUnsaved = unsaved
			appLockClosing = false
			showProtectedStorageGate(atrest.ErrLocked, func() {
				suspendAutosave = false
				lockIncomingPaused = false
			})
			if reload && lockReload != nil {
				lockReload()
			}
		})
	}()
}

// showProtectedStorageGate reads public key metadata only. It never seeds,
// deletes, repairs automatically, or offers a destructive reset action.
func showProtectedStorageGate(cause error, onReady func()) {
	doc := js.Global().Get("document")
	for _, callback := range protectedGateCallbacks {
		callback.Release()
	}
	protectedGateCallbacks = nil
	if old := doc.Call("getElementById", appLockGateID); old.Truthy() {
		old.Call("remove")
	}
	gate := doc.Call("createElement", "div")
	gate.Set("id", appLockGateID)
	gate.Call("setAttribute", "role", "dialog")
	gate.Call("setAttribute", "aria-modal", "true")
	gate.Call("setAttribute", "aria-labelledby", "cf-protected-title")
	gate.Get("style").Set("cssText", "position:fixed;inset:0;z-index:var(--z-lock, 9500);display:grid;place-items:center;background:var(--bg,#111);color:var(--text,#f4f4f5);padding:var(--space-4);")
	card := doc.Call("createElement", "div")
	card.Set("className", "card")
	card.Get("style").Set("cssText", "display:flex;flex-direction:column;gap:var(--space-3);width:min(90vw,400px);padding:var(--space-5);background:var(--bg-elev,#1a1a1d);border:1px solid var(--border,#444);border-radius:var(--radius-lg);box-shadow:var(--shadow-lg,0 20px 60px rgba(0,0,0,.45));")
	gate.Call("appendChild", card)
	brandRow := doc.Call("createElement", "div")
	brandRow.Get("style").Set("cssText", "display:flex;align-items:center;gap:var(--space-2);")
	brandMark := doc.Call("createElement", "span")
	brandMark.Set("className", "brand-mark")
	brandMark.Set("textContent", "C")
	brandName := doc.Call("createElement", "span")
	brandName.Get("style").Set("cssText", "font-weight:var(--font-weight-semibold);font-size:var(--font-size-lg);color:var(--text);")
	brandName.Set("textContent", protectedGateText("app.name"))
	brandRow.Call("appendChild", brandMark)
	brandRow.Call("appendChild", brandName)
	card.Call("appendChild", brandRow)
	add := func(tag, id, text string) js.Value {
		e := doc.Call("createElement", tag)
		e.Set("id", id)
		e.Set("textContent", text)
		card.Call("appendChild", e)
		return e
	}
	titleText := protectedGateText("enc31.title")
	initialMsg := protectedGateText("enc31.preserved")
	newerVersion := errors.Is(cause, atrest.ErrUnsupportedEnvelopeVersion)
	if errors.Is(cause, atrest.ErrLocked) {
		titleText = protectedGateText("enc31.unlockTitle")
		initialMsg = protectedGateText("enc31.perTabScope")
		if lockLeftUnsaved {
			initialMsg = protectedGateText("enc31.unsaved")
		}
	} else if newerVersion {
		initialMsg = protectedGateText("enc31.newerVersion")
	}
	title := add("h1", "cf-protected-title", titleText)
	title.Get("style").Set("cssText", "margin:0;font-size:var(--font-size-xl);font-weight:var(--font-weight-semibold);color:var(--text);")
	message := add("p", "cf-applock-msg", initialMsg)
	message.Get("style").Set("cssText", "margin:0;font-size:var(--font-size-sm);color:var(--text-dim);")
	message.Call("setAttribute", "role", "status")
	message.Call("setAttribute", "aria-live", "polite")
	progress := add("progress", "cf-protected-progress", "")
	progress.Call("setAttribute", "aria-label", protectedGateText("enc31.opening"))
	progress.Get("style").Set("cssText", "display:none;width:100%;height:0.5rem;accent-color:var(--accent,#2e8b57);")
	input := add("input", "cf-applock-input", "")
	input.Set("className", "set-input")
	input.Set("type", "password")
	input.Set("placeholder", protectedGateText("enc31.passcode"))
	input.Call("setAttribute", "aria-label", protectedGateText("enc31.passcode"))
	input.Call("setAttribute", "autocomplete", "current-password")
	unlock := add("button", "cf-protected-unlock", protectedGateText("enc31.unlock"))
	unlock.Set("type", "button")
	unlock.Set("className", "btn btn-primary")
	recovery := add("button", "cf-protected-recovery", protectedGateText("enc31.recovery"))
	recovery.Set("type", "button")
	recovery.Set("className", "btn btn-ghost")
	passkey := add("button", "cf-protected-passkey", protectedGateText("enc31.passkey"))
	passkey.Set("type", "button")
	passkey.Set("className", "btn btn-secondary")
	passkey.Get("style").Set("display", "none")
	if lockedPasskey[0] != "" {
		passkey.Get("style").Set("display", "block")
	}

	repair := add("button", "cf-protected-repair", protectedGateText("enc31.repair"))
	repair.Set("type", "button")
	repair.Set("className", "btn btn-secondary")
	repair.Get("style").Set("display", "none")
	help := add("button", "cf-protected-help", protectedGateText("enc31.help"))
	help.Set("type", "button")
	help.Set("className", "btn btn-ghost")
	state := browserstore.SecureKeyState()
	legacy := errors.Is(cause, errLegacyDatasetLocked)
	pendingChange := errors.Is(cause, errPendingLockTransition)
	unlock.Set("disabled", newerVersion || (!legacy && !pendingChange && (state == nil || !state.AppLock)))
	canRecover := false
	if state != nil && state.Ring != nil {
		for _, w := range state.Ring.Current().Wraps {
			if w.Kind == keyring.WrapRecovery {
				canRecover = true
			}
		}
	}
	recovery.Set("disabled", newerVersion || legacy || pendingChange || !canRecover)
	if !canRecover {
		recovery.Get("style").Set("display", "none")
	}
	if newerVersion {
		input.Set("disabled", true)
	}
	if pendingChange {
		unlock.Set("textContent", protectedGateText("enc31.retry"))
		input.Set("disabled", true)
	}
	useRecovery, busy, explicitlyUnlocked, finished := false, false, false, false
	var attemptStartedMs float64
	controls := []js.Value{input, unlock, recovery, passkey, repair, help}
	var disabledBefore []bool
	setBusy := func(on bool) {
		busy = on
		gate.Call("setAttribute", "aria-busy", strconv.FormatBool(on))
		if on {
			disabledBefore = make([]bool, len(controls))
			for i, control := range controls {
				disabledBefore[i] = control.Get("disabled").Truthy()
				control.Set("disabled", true)
			}
			title.Set("textContent", protectedGateText("enc31.openingTitle"))
			message.Set("textContent", protectedGateText("enc31.opening"))
			progress.Get("style").Set("display", "block")
		} else {
			for i, control := range controls {
				control.Set("disabled", disabledBefore[i])
			}
			title.Set("textContent", titleText)
			progress.Get("style").Set("display", "none")
		}
	}
	needsRepair := errors.Is(cause, atrest.ErrMissingDeviceKey)
	finish := func() {
		if finished {
			return
		}
		finished = true
		input.Set("value", "")
		retry := lockLeftUnsaved
		lockLeftUnsaved = false
		unlockGate(doc, gate)
		if onReady != nil {
			onReady()
		}
		if retry {
			uistate.RequestPersist()
		}
	}
	completed := func(err error) {
		elapsedMs := int64(0)
		if attemptStartedMs > 0 {
			elapsedMs = int64(js.Global().Get("Date").Call("now").Float() - attemptStartedMs)
		}
		slog.Info("applock unlock completed", "ok", err == nil, "duration_ms", elapsedMs)
		setBusy(false)
		if err != nil {
			if errors.Is(err, atrest.ErrUnsupportedEnvelopeVersion) {
				message.Set("textContent", protectedGateText("enc31.newerVersion"))
				input.Set("value", "")
				input.Set("disabled", true)
				unlock.Set("disabled", true)
				recovery.Set("disabled", true)
				return
			}
			message.Set("textContent", protectedGateText("enc31.failed"))
			input.Set("value", "")
			input.Call("focus")
			return
		}
		explicitlyUnlocked = true
		if needsRepair {
			message.Set("textContent", protectedGateText("enc31.repairPrompt"))
			repair.Get("style").Set("display", "block")
			unlock.Set("textContent", protectedGateText("enc31.continue"))
			recovery.Set("disabled", true)
			input.Set("value", "")
			input.Set("disabled", true)
			return
		}
		finish()
	}
	attempt := func() {
		if busy {
			return
		}
		if explicitlyUnlocked {
			finish()
			return
		}
		if unlock.Get("disabled").Bool() {
			return
		}
		secret := input.Get("value").String()
		attemptStartedMs = js.Global().Get("Date").Call("now").Float()
		setBusy(true)
		if pendingChange {
			go func() { _, _, err := recoverSecureLockTransition(); completed(err) }()
		} else if legacy {
			unlockLegacyProfile(secret, completed)
		} else {
			unlockProtectedSession(secret, useRecovery, completed)
		}
	}
	listen := func(e js.Value, event string, f func()) {
		cb := js.FuncOf(func(js.Value, []js.Value) any { f(); return nil })
		e.Call("addEventListener", event, cb)
		protectedGateCallbacks = append(protectedGateCallbacks, cb)
	}
	listen(unlock, "click", attempt)
	listen(passkey, "click", func() {
		if busy || explicitlyUnlocked {
			return
		}
		setBusy(true)
		unlockWithPasskey(doc, gate, completed)
	})
	listen(recovery, "click", func() {
		if busy || recovery.Get("disabled").Bool() {
			return
		}
		useRecovery = !useRecovery
		label := "enc31.passcode"
		action := "enc31.recovery"
		if useRecovery {
			label = "enc31.recoveryLabel"
			action = "enc31.usePasscode"
		}
		recovery.Set("textContent", protectedGateText(action))
		input.Set("placeholder", protectedGateText(label))
		input.Call("setAttribute", "aria-label", protectedGateText(label))
		unlock.Set("disabled", false)
		input.Set("value", "")
		input.Call("focus")
	})
	listen(repair, "click", func() {
		if busy || !explicitlyUnlocked {
			return
		}
		busy = true
		browserstore.RepairDeviceSecure(func(err error) {
			busy = false
			if err != nil {
				message.Set("textContent", protectedGateText("enc31.repairFailed"))
				return
			}
			finish()
		})
	})
	listen(help, "click", func() { message.Set("textContent", protectedGateText("enc31.helpText")) })
	key := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) > 0 && args[0].Get("key").String() == "Enter" {
			args[0].Call("preventDefault")
			attempt()
		}
		if len(args) > 0 && args[0].Get("key").String() == "Tab" {
			controls := []js.Value{input, unlock, recovery, passkey, repair, help}
			var enabled []js.Value
			for _, e := range controls {
				if !e.Get("disabled").Truthy() && e.Get("style").Get("display").String() != "none" {
					enabled = append(enabled, e)
				}
			}
			if len(enabled) > 0 {
				first, last := enabled[0], enabled[len(enabled)-1]
				if args[0].Get("shiftKey").Bool() && doc.Get("activeElement").Equal(first) {
					args[0].Call("preventDefault")
					last.Call("focus")
				} else if !args[0].Get("shiftKey").Bool() && doc.Get("activeElement").Equal(last) {
					args[0].Call("preventDefault")
					first.Call("focus")
				}
			}
		}
		return nil
	})
	gate.Call("addEventListener", "keydown", key)
	protectedGateCallbacks = append(protectedGateCallbacks, key)
	doc.Get("body").Call("appendChild", gate)
	if root := doc.Call("getElementById", "app"); root.Truthy() {
		root.Set("inert", true)
	}
	setMuzakLocked(true)
	input.Call("focus")
}

// setPasscodeFlow opens the in-app passcode setup form (no refresh callback —
// used from the command palette, which closes on its own).
func setPasscodeFlow() { showAppLockSetup(nil) }

// appLockOnDone is invoked after the setup form successfully enables the lock, so
// a caller (e.g. the Settings panel) can refresh. Set on each open.
var appLockOnDone func()

// escT returns an HTML-escaped translated string, for safe innerHTML interpolation.
func escT(key string) string { return htmlEscaper.Replace(uistate.T(key)) }

// autoLockIfIdle locks the app when the lock is active, idleMinutes meets the
// configured window, and the gate is not already displayed.
func autoLockIfIdle(doc js.Value, c applock.Config, idleMinutes int) bool {
	if !c.Active() || c.AutoLockMinutes <= 0 || !c.ShouldAutoLock(idleMinutes) {
		return false
	}
	if doc.Truthy() {
		gate := doc.Call("getElementById", appLockGateID)
		if !gate.IsNull() && !gate.IsUndefined() && gate.Get("style").Get("display").String() != "none" {
			return false
		}
	}
	lockTrigger()
	return true
}

// wireAutoLock arms an inactivity timer that re-shows the gate after the
// configured auto-lock window. Registered once at boot; activity (pointer/key/
// scroll) resets the idle clock, and a periodic check re-locks once idle passes
// the window. The listeners live for the app's lifetime (intentionally not
// released). No-op behaviorally until a lock with a positive window is set.
func wireAutoLock() {
	doc := js.Global().Get("document")
	if doc.IsNull() || doc.IsUndefined() {
		return
	}
	now := func() float64 { return js.Global().Get("Date").Call("now").Float() }
	last := now()

	reset := js.FuncOf(func(js.Value, []js.Value) any { last = now(); return nil })
	passive := js.ValueOf(map[string]any{"passive": true})
	for _, ev := range []string{"mousemove", "touchstart", "scroll"} {
		doc.Call("addEventListener", ev, reset, passive)
	}
	for _, ev := range []string{"keydown", "click"} {
		doc.Call("addEventListener", ev, reset)
	}

	check := js.FuncOf(func(js.Value, []js.Value) any {
		if !autoLockIfIdle(doc, loadAppLock(), int((now()-last)/60000)) {
			return nil
		}
		last = now()
		return nil
	})
	js.Global().Call("setInterval", check, 30000)
}
