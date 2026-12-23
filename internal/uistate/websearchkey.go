// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"errors"
	"strings"
	"sync"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/browserstore"
)

// WebSearchCredentialKey holds the optional web-search API key in encrypted
// device-only browser storage, outside household SQLite data and sync.
const WebSearchCredentialKey = "cashflux:cred:websearch"

// webSearchKeyStore is the legacy household settingskv key migrated once on
// boot/unlock into WebSearchCredentialKey.
const webSearchKeyStore = "cashflux:websearch-key"

// webSearchAllowedKey records whether the person has explicitly opted into web
// lookups (web_search / fetch_webpage) on this device. Off by default and kept
// outside the household dataset so imports and other devices cannot enable it.
const webSearchAllowedKey = "cashflux:websearch-allowed"

var webSearchMigrateMu sync.Mutex

// PersistWebSearchKey saves (or clears, when blank) the web-search API key in
// encrypted device-only storage. It never writes to household settingskv.
func PersistWebSearchKey(key string) {
	key = strings.TrimSpace(key)
	if key == "" {
		browserstore.RemoveDurable(WebSearchCredentialKey, func(err error) {
			if err == nil && SettingKVGet(webSearchKeyStore) != "" {
				SettingKVDelete(webSearchKeyStore)
			}
		})
		return
	}
	browserstore.SetDurable(WebSearchCredentialKey, key, func(err error) {
		if err == nil && SettingKVGet(webSearchKeyStore) != "" {
			SettingKVDelete(webSearchKeyStore)
		}
	})
}

// LoadWebSearchKey reads the web-search API key from device-only encrypted
// storage, falling back to a not-yet-migrated legacy settingskv entry when the
// device is unlocked. Returns "" while locked.
func LoadWebSearchKey() string {
	if browserstore.Locked() {
		return ""
	}
	if v := strings.TrimSpace(browserstore.GetString(WebSearchCredentialKey)); v != "" {
		return v
	}
	return strings.TrimSpace(SettingKVGet(webSearchKeyStore))
}

// MigrateWebSearchKey moves a legacy cashflux:websearch-key from household
// settingskv into encrypted device-only storage (cashflux:cred:websearch).
// It verifies the durable write by reading it back before deleting the legacy
// key, never overwrites an existing device credential, and deletes nothing if
// storage is locked or any write/read fails.
func MigrateWebSearchKey() error {
	webSearchMigrateMu.Lock()
	defer webSearchMigrateMu.Unlock()

	if browserstore.Locked() || appstate.Default == nil {
		return nil
	}
	existing, present, err := browserstore.GetSecure(WebSearchCredentialKey)
	if err != nil {
		return err
	}
	legacy := strings.TrimSpace(SettingKVGet(webSearchKeyStore))
	if present && strings.TrimSpace(existing) != "" {
		// Device credential already exists: never overwrite it from settingskv.
		if legacy != "" {
			SettingKVDelete(webSearchKeyStore)
		}
		return nil
	}
	if legacy == "" {
		return nil
	}

	done := make(chan error, 1)
	browserstore.SetDurable(WebSearchCredentialKey, legacy, func(err error) { done <- err })
	if err := <-done; err != nil {
		return err
	}
	verified, ok, err := browserstore.GetSecure(WebSearchCredentialKey)
	if err != nil {
		return err
	}
	if !ok || strings.TrimSpace(verified) != legacy {
		return errors.New("web search key migration verification failed")
	}
	SettingKVDelete(webSearchKeyStore)
	return nil
}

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
