// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/appstate"
)

// Restored returns what to tell a person after a backup or a file took the place of their household:
// done, and then the exchange rates in it that could not be read. Those do not keep a backup from coming
// back, but amounts in these currencies count as having no rate. The result says whether there are any.
func Restored(done string) (text string, unread bool) {
	codes := appstate.Default.Settings().Unreadable()
	if len(codes) == 0 {
		return done, false
	}
	return strings.TrimSpace(done + " " + T("settings.restoredUnread", strings.Join(codes, ", "))), true
}
