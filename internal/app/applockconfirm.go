// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/lock/browserlock"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// appLockTries keeps the wrong tries, for this version of the app and the next.
var appLockTries browserlock.Tries

// readPasskey is replaced in tests, which have no passkey.
var readPasskey = passcodeByPasskey

// confirmPasscode runs onOK for a person who knows the passcode of this device, and at once when there
// is none. With a passkey, the device asks for that first.
// Whoever does not use it then types the passcode.
func confirmPasscode(title string, onOK func()) {
	if !loadAppLock().Enabled {
		onOK()
		return
	}
	if !hasPasskey() {
		askPasscode(title, onOK)
		return
	}
	readPasskey(func(passcode string, err error) {
		if err != nil || !rightPasscode(passcode) {
			askPasscode(title, onOK)
			return
		}
		onOK()
	})
}

// rightPasscode reports whether this is the passcode. The one that opened this page counts as well, in
// case the stored check of it is damaged.
func rightPasscode(entered string) bool {
	return entered != "" && (loadAppLock().Verify(entered) || entered == activePasscode)
}

// askPasscode asks for the passcode and calls onOK only when it is correct. The prompt uses the shared
// dialog, so onOK runs inside the click that confirms the passcode, which keeps the user activation the
// clipboard needs. A wrong passcode posts a notice and asks again, and after a few of them a person has
// to wait. The try is kept as wrong before it is checked, so that closing the page does not undo it.
func askPasscode(title string, onOK func()) {
	uistate.PromptSecret(title, func(ok bool, entered string) {
		entered = strings.TrimSpace(entered)
		if !ok {
			return
		}
		if good, wait := uistate.AppLockTry(appLockTries, entered, rightPasscode); !good {
			if !postWait(wait) {
				uistate.PostNotice(uistate.T("creds.reauthWrong"), true)
				askPasscode(title, onOK)
			}
			return
		}
		onOK()
	})
}

// postWait says how long a person has to wait, if at all.
func postWait(wait time.Duration) bool {
	if wait <= 0 {
		return false
	}
	text := uistate.T("applock.waitOne")
	if minutes := int((wait + time.Minute - 1) / time.Minute); minutes > 1 {
		text = uistate.T("applock.waitMany", minutes)
	}
	uistate.PostNotice(text, true)
	return true
}
