// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/browserstore"
)

func TestWebSearchAllowedDefaultsOffAndStaysOnDevice(t *testing.T) {
	app := txFilterInitialApp(t)
	before := browserstore.GetString(webSearchAllowedKey)
	browserstore.Remove(webSearchAllowedKey)
	t.Cleanup(func() {
		if before == "" {
			browserstore.Remove(webSearchAllowedKey)
		} else {
			browserstore.SetMemory(webSearchAllowedKey, before)
		}
	})

	if WebSearchAllowed() {
		t.Fatal("WebSearchAllowed() = true by default, want false")
	}
	SetWebSearchAllowed(true)
	if !WebSearchAllowed() {
		t.Fatal("WebSearchAllowed() = false after enabling")
	}
	file, err := app.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(file), webSearchAllowedKey) {
		t.Fatal("device-local web search opt-in leaked into household export")
	}
	SetWebSearchAllowed(false)
	if WebSearchAllowed() {
		t.Fatal("WebSearchAllowed() = true after disabling")
	}
}
