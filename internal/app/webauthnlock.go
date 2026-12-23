// SPDX-License-Identifier: MIT

//go:build js && wasm

// WebAuthn PRF passkeys wrap the legacy session passcode. Same-page unlock
// recovers it from a page-memory metadata snapshot, then unlocks the secure WDK
// before hydration. Cold-boot PRF unlock needs a key-service passkey-wrap API.
// All three persisted passkey records are protected by browserstore.
package app

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/webauthn"
)

// Protected browserstore key names for the WebAuthn PRF passkey state.
const (
	webauthnCredKey  = "cashflux:webauthn-credid"
	webauthnSaltKey  = "cashflux:webauthn-salt"
	webauthnVaultKey = "cashflux:webauthn-vault"
	webauthnModalID  = "cf-webauthn-modal"
)

// webauthnRPID returns the relying-party ID for WebAuthn ceremonies. Uses the
// current page hostname, falling back to "localhost" for local dev.
func webauthnRPID() string {
	hostname := js.Global().Get("location").Get("hostname").String()
	if hostname == "" {
		return "localhost"
	}
	return hostname
}

// lockedPasskey is a page-memory snapshot of already decrypted PRF metadata.
// Cold boot cannot read the legacy protected records until the WDK is open;
// supporting that case requires a PRF wrap in the secure key-service API.
var lockedPasskey [3]string

func rememberPasskeyForLock() {
	lockedPasskey = [3]string{lsGet(webauthnCredKey), lsGet(webauthnSaltKey), lsGet(webauthnVaultKey)}
}

// hasPasskey reports whether all three passkey state keys are present in
// the protected store or page-memory lock snapshot. True iff a credential was successfully registered.
func hasPasskey() bool {
	return (lockedPasskey[0] != "" && lockedPasskey[1] != "" && lockedPasskey[2] != "") || lsGet(webauthnCredKey) != "" &&
		lsGet(webauthnSaltKey) != "" &&
		lsGet(webauthnVaultKey) != ""
}

// clearPasskeyThen invalidates all PRF metadata atomically, acknowledging only
// the durable encrypted commit. Failed removal retains the session snapshot.
func clearPasskeyThen(done func(error)) {
	browserstore.SetSecureBatch(map[string]string{
		webauthnCredKey: "", webauthnSaltKey: "", webauthnVaultKey: "",
	}, nil, func(err error) {
		if err == nil {
			lockedPasskey = [3]string{}
		}
		if done != nil {
			done(err)
		}
	})
}

// registerPasskey runs the full registration ceremony:
//  1. Generates a stable 32-byte PRF salt and a fresh user ID.
//  2. Calls webauthn.Register() to create the credential.
//  3. Calls webauthn.GetPRF() with the new credential and salt to obtain the
//     32-byte PRF output.
//  4. Calls encryptVaultWithPRF() to wrap the active session passcode.
//  5. Persists credential ID (base64), salt (base64), and vault (JSON) to
//     the encrypted browser store.
//
// A non-nil error means any step failed; the passcode gate is unaffected.
// registerPasskey must only be called when the lock is enabled (activePasscode
// non-empty), i.e. from the passkey manager opened from Settings → Security.
func registerPasskey(onDone func(err error)) {
	if activePasscode == "" {
		onDone(errors.New("webauthn register: no active passcode — enable app lock first"))
		return
	}

	// Generate 32-byte PRF salt (constant per credential; stored in localStorage).
	salt := make([]byte, 32)
	if _, err := rand.Read(salt); err != nil {
		onDone(fmt.Errorf("webauthn register: salt generation: %w", err))
		return
	}

	// Stable per-device user ID (opaque to the RP; not a username).
	userIDBuf := make([]byte, 16)
	if _, err := rand.Read(userIDBuf); err != nil {
		onDone(fmt.Errorf("webauthn register: userID generation: %w", err))
		return
	}
	userID := base64.URLEncoding.EncodeToString(userIDBuf)

	rpID := webauthnRPID()
	saltB64 := base64.StdEncoding.EncodeToString(salt)

	webauthn.Register(rpID, userID, "CashFlux User", func(credentialID []byte, err error) {
		if err != nil {
			onDone(fmt.Errorf("webauthn register: ceremony: %w", err))
			return
		}

		// Immediately exercise GetPRF to obtain the key material for wrapping.
		webauthn.GetPRF(rpID, credentialID, salt, func(prf32 []byte, err error) {
			if err != nil {
				onDone(fmt.Errorf("webauthn register: GetPRF: %w", err))
				return
			}

			// Capture the passcode at the time of registration (local var so
			// the closure doesn't rely on activePasscode still matching later).
			passcodeSnapshot := activePasscode

			encryptVaultWithPRF(passcodeSnapshot, prf32, func(vaultJSON []byte, err error) {
				if err != nil {
					onDone(fmt.Errorf("webauthn register: vault encrypt: %w", err))
					return
				}
				if activePasscode != passcodeSnapshot {
					onDone(errors.New("webauthn register: passcode changed during registration"))
					return
				}
				browserstore.SetSecureBatch(map[string]string{
					webauthnCredKey:  base64.StdEncoding.EncodeToString(credentialID),
					webauthnSaltKey:  saltB64,
					webauthnVaultKey: string(vaultJSON),
				}, nil, onDone)
			})
		})
	})
}

// unlockWithPasskey runs the authentication ceremony to recover the passcode
// from the PRF vault, then unlocks protected storage before reporting success.
// A non-nil error means any step failed — the caller must keep the passcode
// gate visible and functional. Never panics; never wipes data.
func unlockWithPasskey(doc, gate js.Value, onDone func(err error)) {
	passcodeByPasskey(func(passcode string, err error) {
		if err != nil {
			onDone(err)
			return
		}
		unlockProtectedSession(passcode, false, func(err error) {
			if err != nil {
				onDone(fmt.Errorf("webauthn unlock: protected storage: %w", err))
				return
			}
			onDone(nil)
		})
	})
}

// passcodeByPasskey runs the authentication ceremony and returns the passcode
// that the passkey keeps. Every call asks the person again.
func passcodeByPasskey(onDone func(passcode string, err error)) {
	fail := func(what string, err error) { onDone("", fmt.Errorf("webauthn unlock: %s: %w", what, err)) }
	credB64 := lsGet(webauthnCredKey)
	saltB64 := lsGet(webauthnSaltKey)
	vaultRaw := lsGet(webauthnVaultKey)
	if lockedPasskey[0] != "" {
		credB64, saltB64, vaultRaw = lockedPasskey[0], lockedPasskey[1], lockedPasskey[2]
	}

	if credB64 == "" || saltB64 == "" || vaultRaw == "" {
		onDone("", errors.New("webauthn unlock: passkey not registered"))
		return
	}

	credentialID, err := base64.StdEncoding.DecodeString(credB64)
	if err != nil {
		fail("bad credentialID base64", err)
		return
	}
	salt, err := base64.StdEncoding.DecodeString(saltB64)
	if err != nil {
		fail("bad salt base64", err)
		return
	}

	webauthn.GetPRF(webauthnRPID(), credentialID, salt, func(prf32 []byte, err error) {
		if err != nil {
			fail("GetPRF", err)
			return
		}
		decryptVaultWithPRF([]byte(vaultRaw), prf32, func(passcode string, err error) {
			if err != nil {
				fail("vault decrypt", err)
				return
			}
			onDone(passcode, nil)
		})
	})
}

// showPasskeyManager checks WebAuthn/PRF availability asynchronously, then
// builds or re-shows the passkey management modal. Called from the Settings
// Security section "Manage passkey" button. If the modal already exists it is
// re-shown with refreshed state.
func showPasskeyManager() {
	webauthn.Available(func(available bool) {
		doc := js.Global().Get("document")
		if doc.IsNull() || doc.IsUndefined() {
			return
		}
		// Re-use existing modal if already built.
		if m := doc.Call("getElementById", webauthnModalID); !m.IsNull() && !m.IsUndefined() {
			setOverlayShown(m, m, true)
			refreshPasskeyMgrState(doc, available)
			return
		}
		buildPasskeyManager(doc, available)
	})
}

// buildPasskeyManager creates the passkey management modal and appends it to
// <body>. available indicates whether the browser supports WebAuthn+PRF.
func buildPasskeyManager(doc js.Value, available bool) {
	ov := doc.Call("createElement", "div")
	ov.Set("id", webauthnModalID)
	ov.Get("style").Set("cssText", "position:fixed;inset:0;z-index:var(--z-modal);display:grid;place-items:center;background:rgba(0,0,0,0.6);")
	ov.Call("setAttribute", "role", "dialog")
	ov.Call("setAttribute", "aria-modal", "true")
	ov.Call("setAttribute", "aria-label", uistate.T("webauthn.setupTitle"))

	card := doc.Call("createElement", "div")
	card.Get("style").Set("cssText", "display:flex;flex-direction:column;gap:var(--space-3);width:min(90vw,340px);padding:var(--space-4);background:var(--bg-elev,#1a1a1d);color:var(--text,#f4f4f5);border:1px solid var(--border,#2a2a2c);border-radius:var(--radius-lg);box-shadow:0 12px 40px rgba(0,0,0,0.5);")
	card.Set("innerHTML",
		`<div style="font-size:var(--font-size-lg);font-weight:var(--font-weight-semibold);">`+escT("webauthn.setupTitle")+`</div>`+
			`<div style="font-size:var(--font-size-md);opacity:0.75;">`+escT("webauthn.setupDesc")+`</div>`+
			`<div id="cf-wa-status" aria-live="polite" role="status" style="font-size:var(--font-size-sm);min-height:1.2em;"></div>`+
			`<div id="cf-wa-actions" style="display:flex;gap:var(--space-2);flex-direction:column;"></div>`+
			`<div style="display:flex;justify-content:flex-end;margin-top:var(--space-1);">`+
			`<button id="cf-wa-close" type="button" style="padding:var(--space-2) var(--space-4);border-radius:var(--radius-md);border:1px solid var(--border,#2a2a2c);background:transparent;color:inherit;cursor:pointer;">`+
			escT("action.cancel")+`</button></div>`)

	ov.Call("appendChild", card)
	doc.Get("body").Call("appendChild", ov)

	closeCb := js.FuncOf(func(js.Value, []js.Value) any {
		setOverlayShown(ov, ov, false)
		return nil
	})
	doc.Call("getElementById", "cf-wa-close").Call("addEventListener", "click", closeCb)

	refreshPasskeyMgrState(doc, available)
}

// refreshPasskeyMgrState updates the passkey manager modal action buttons based
// on the current hasPasskey() state and availability. Safe to call repeatedly.
func refreshPasskeyMgrState(doc js.Value, available bool) {
	// Clear the status message.
	if st := doc.Call("getElementById", "cf-wa-status"); !st.IsNull() && !st.IsUndefined() {
		st.Set("textContent", "")
		st.Get("style").Set("color", "")
	}
	registered := hasPasskey()
	wirePasskeyMgrButtons(doc, registered, available)
}

// setPasskeyMgrStatus sets the text and color of the status message element
// inside the passkey manager modal. isErr=true uses the danger color.
func setPasskeyMgrStatus(doc js.Value, msg string, isErr bool) {
	el := doc.Call("getElementById", "cf-wa-status")
	if el.IsNull() || el.IsUndefined() {
		return
	}
	el.Set("textContent", msg)
	if isErr {
		el.Get("style").Set("color", "var(--danger,#d8716f)")
	} else {
		el.Get("style").Set("color", "var(--ok-text,#52c278)")
	}
}

// wirePasskeyMgrButtons replaces the action-button area of the passkey manager
// with the appropriate button(s) for the current registered/available state.
func wirePasskeyMgrButtons(doc js.Value, registered, available bool) {
	actionsEl := doc.Call("getElementById", "cf-wa-actions")
	if actionsEl.IsNull() || actionsEl.IsUndefined() {
		return
	}
	// Clear existing buttons.
	actionsEl.Set("innerHTML", "")

	if !available && !registered {
		// Device/browser doesn't support WebAuthn+PRF and no credential stored.
		notAvailEl := doc.Call("createElement", "div")
		notAvailEl.Get("style").Set("cssText", "font-size:var(--font-size-md);opacity:0.7;font-style:italic;")
		notAvailEl.Set("textContent", uistate.T("webauthn.notAvailable"))
		actionsEl.Call("appendChild", notAvailEl)
		return
	}

	if registered {
		// Show "Remove passkey" danger button.
		removeBtn := doc.Call("createElement", "button")
		removeBtn.Set("type", "button")
		removeBtn.Set("textContent", uistate.T("webauthn.removeBtn"))
		removeBtn.Get("style").Set("cssText", "padding:var(--space-3) var(--space-3);min-height:44px;border-radius:var(--radius-md);border:1px solid var(--danger,#d8716f);background:transparent;color:var(--danger,#d8716f);cursor:pointer;font-size:var(--font-size-md);font-weight:var(--font-weight-semibold);")
		actionsEl.Call("appendChild", removeBtn)
		removeCb := js.FuncOf(func(js.Value, []js.Value) any {
			if !js.Global().Call("confirm", uistate.T("webauthn.removeConfirm")).Bool() {
				return nil
			}
			clearPasskeyThen(func(err error) {
				if err != nil {
					setPasskeyMgrStatus(doc, uistate.T("webauthn.unlockFail"), true)
					return
				}
				setPasskeyMgrStatus(doc, uistate.T("webauthn.removedOK"), false)
				wirePasskeyMgrButtons(doc, false, available)
			})
			return nil
		})
		removeBtn.Call("addEventListener", "click", removeCb)
		return
	}

	// Show "Register passkey" button when available but not yet registered.
	registerBtn := doc.Call("createElement", "button")
	registerBtn.Set("type", "button")
	registerBtn.Set("textContent", uistate.T("webauthn.registerBtn"))
	registerBtn.Get("style").Set("cssText", "padding:var(--space-3) var(--space-3);min-height:44px;border-radius:var(--radius-md);border:0;background:color-mix(in srgb, var(--accent,#2e8b57) 72%, #000 28%);color:#ffffff;font-weight:var(--font-weight-semibold);cursor:pointer;font-size:var(--font-size-md);")
	actionsEl.Call("appendChild", registerBtn)

	registerCb := js.FuncOf(func(js.Value, []js.Value) any {
		registerBtn.Set("disabled", true)
		registerPasskey(func(err error) {
			registerBtn.Set("disabled", false)
			if err != nil {
				setPasskeyMgrStatus(doc, uistate.T("webauthn.setupFail"), true)
				return
			}
			setPasskeyMgrStatus(doc, uistate.T("webauthn.setupOK"), false)
			wirePasskeyMgrButtons(doc, true, available)
		})
		return nil
	})
	registerBtn.Call("addEventListener", "click", registerCb)
}
