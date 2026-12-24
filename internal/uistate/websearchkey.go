// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import "github.com/monstercameron/CashFlux/internal/browserstore"

// webSearchKeyStore holds an optional API key for the webpage reader (r.jina.ai),
// for users who want higher-limit page reading.
const webSearchKeyStore = "cashflux:websearch-key"

// webSearchAllowedKey records whether the person has explicitly opted into web
// lookups (web_search / fetch_webpage) on this device. Off by default and kept
// outside the household dataset so imports and other devices cannot enable it.
const webSearchAllowedKey = "cashflux:websearch-allowed"

// PersistWebSearchKey saves (or clears, when blank) the webpage reader API key.
func PersistWebSearchKey(key string) {
	if key == "" {
		SettingKVDelete(webSearchKeyStore)
		return
	}
	SettingKVSet(webSearchKeyStore, key)
}

// LoadWebSearchKey reads the webpage reader API key, or "" when none is set.
func LoadWebSearchKey() string { return SettingKVGet(webSearchKeyStore) }

// WebSearchAllowed reports whether the user has opted into assistant web search
// and webpage fetching on this device. Disabled by default.
func WebSearchAllowed() bool {
	return browserstore.GetString(webSearchAllowedKey) == "1"
}

// SetWebSearchAllowed records the device-local opt-in for assistant web lookups.
func SetWebSearchAllowed(allowed bool) {
	if !allowed {
		browserstore.Remove(webSearchAllowedKey)
		return
	}
	browserstore.Set(webSearchAllowedKey, "1")
}
