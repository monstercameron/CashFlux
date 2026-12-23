// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"io"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
)

// A backup comes back also with a rate that can't be read, and the person is told which one.
func TestRestoredNamesTheRatesThatCannotBeRead(t *testing.T) {
	app, err := appstate.New(io.Discard, true)
	if err != nil {
		t.Fatal(err)
	}
	before := appstate.Default
	appstate.Default = app
	defer func() { appstate.Default = before }()
	if text, unread := Restored("Done."); text != "Done." || unread {
		t.Errorf("nothing is wrong: %q, %v", text, unread)
	}
	if err := app.ImportJSONWithBlobs([]byte(`{"schemaVersion":2,"settings":{"baseCurrency":"USD","fxRates":{"CHF":"one point one","CAD":"?","EUR":1.08}}}`)); err != nil {
		t.Fatal(err)
	}
	if text, unread := Restored("Done."); text != "Done. "+T("settings.restoredUnread", "CAD, CHF") || !unread {
		t.Errorf("two rates cannot be read: %q, %v", text, unread)
	}
}
