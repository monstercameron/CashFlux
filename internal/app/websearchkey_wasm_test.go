// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"bytes"
	"syscall/js"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

func TestWebSearchKeyLivesInEncryptedDeviceStorageNotHousehold(t *testing.T) {
	solp22Storage(t)
	oldApp := appstate.Default
	app, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	appstate.Default = app
	t.Cleanup(func() {
		browserstore.RemoveDurable(uistate.WebSearchCredentialKey, nil)
		browserstore.Barrier()
		appstate.Default = oldApp
		_ = app.Store().Close()
	})
	browserstore.RemoveDurable(uistate.WebSearchCredentialKey, nil)
	browserstore.Barrier()

	if got := atrest.Classify(uistate.WebSearchCredentialKey); got != atrest.MustEncrypt {
		t.Fatalf("atrest.Classify(%q) = %v, want MustEncrypt", uistate.WebSearchCredentialKey, got)
	}

	cursorBefore, _, err := app.Store().ChangesSince(0)
	if err != nil {
		t.Fatal(err)
	}

	const key = "ws-device-only-token"
	uistate.PersistWebSearchKey(key)
	browserstore.Barrier()

	if got := uistate.LoadWebSearchKey(); got != key {
		t.Fatalf("LoadWebSearchKey() = %q, want %q", got, key)
	}
	if kv := uistate.SettingKVGet("cashflux:websearch-key"); kv != "" {
		t.Fatalf("web search key leaked into household settingskv: %q", kv)
	}
	_, changes, err := app.Store().ChangesSince(cursorBefore)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 0 {
		t.Fatalf("PersistWebSearchKey produced %d household change journal entries, want 0", len(changes))
	}
	for name, fn := range map[string]func() ([]byte, error){
		"ExportJSON":         app.ExportJSON,
		"ExportJSONRedacted": app.ExportJSONRedacted,
	} {
		raw, err := fn()
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte(key)) {
			t.Errorf("%s contained device web search key", name)
		}
	}
}

func TestWebSearchKeyMigrationSafeguardsAndAppLockLifecycle(t *testing.T) {
	solp22Storage(t)
	oldApp := appstate.Default
	app, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	appstate.Default = app
	t.Cleanup(func() {
		control := js.Global().Get("__fakeIDB")
		for _, field := range []string{"_failNext", "_failNextWrite", "_failNextOpen", "_failNextTransaction"} {
			control.Set(field, js.Null())
		}
		_ = awaitSecureAction(browserstore.DisableAppLockSecure)
		browserstore.RemoveDurable(uistate.WebSearchCredentialKey, nil)
		browserstore.Barrier()
		appstate.Default = oldApp
		_ = app.Store().Close()
	})
	browserstore.RemoveDurable(uistate.WebSearchCredentialKey, nil)
	browserstore.Barrier()

	// 1. Failed write never deletes the legacy settingskv key.
	// Write directly to appstate (avoiding uistate.SettingKVSet's async dataset persist)
	// and drain pending IndexedDB work so failNextWrite hits MigrateWebSearchKey's write.
	if browserstore.Locked() {
		t.Fatal("browserstore unexpectedly locked before migration test")
	}
	if existing, present, err := browserstore.GetSecure(uistate.WebSearchCredentialKey); err != nil || (present && existing != "") {
		t.Fatalf("device web search credential not cleared before test: present=%v existing=%q err=%v", present, existing, err)
	}
	if err := app.SetSettingKV("cashflux:websearch-key", "legacy-search-key"); err != nil {
		t.Fatal(err)
	}
	browserstore.Barrier()
	control := js.Global().Get("__fakeIDB")
	for _, field := range []string{"_failNext", "_failNextWrite", "_failNextOpen", "_failNextTransaction"} {
		control.Set(field, js.Null())
	}
	control.Call("failNextWrite", "QuotaExceededError")
	if err := uistate.MigrateWebSearchKey(); err == nil {
		t.Fatal("MigrateWebSearchKey succeeded despite QuotaExceededError")
	}
	if got := uistate.SettingKVGet("cashflux:websearch-key"); got != "legacy-search-key" {
		t.Fatalf("failed migration altered legacy key: %q", got)
	}

	// 2. Clean migration moves the key into encrypted device storage and removes legacy settingskv.
	if err := uistate.MigrateWebSearchKey(); err != nil {
		t.Fatalf("MigrateWebSearchKey: %v", err)
	}
	if got := uistate.LoadWebSearchKey(); got != "legacy-search-key" {
		t.Fatalf("LoadWebSearchKey after migration = %q, want legacy-search-key", got)
	}
	if kv := uistate.SettingKVGet("cashflux:websearch-key"); kv != "" {
		t.Fatalf("legacy settingskv key remained after verified migration: %q", kv)
	}

	// 3. Existing device credential is never overwritten by a stale settingskv value.
	uistate.SettingKVSet("cashflux:websearch-key", "stale-from-household")
	if err := uistate.MigrateWebSearchKey(); err != nil {
		t.Fatalf("MigrateWebSearchKey with existing device key: %v", err)
	}
	if got := uistate.LoadWebSearchKey(); got != "legacy-search-key" {
		t.Fatalf("existing device key was overwritten: %q", got)
	}
	if kv := uistate.SettingKVGet("cashflux:websearch-key"); kv != "" {
		t.Fatalf("stale legacy settingskv key was not cleared: %q", kv)
	}

	// 4. Device credential survives App Lock enable, passcode change, and disable.
	if err := awaitSecureAction(func(done func(error)) { browserstore.EnableAppLockSecure("pass-one-1234", done) }); err != nil {
		t.Fatalf("EnableAppLockSecure: %v", err)
	}
	if got := uistate.LoadWebSearchKey(); got != "legacy-search-key" {
		t.Fatalf("after enable lock: LoadWebSearchKey = %q", got)
	}
	if err := awaitSecureAction(func(done func(error)) { browserstore.ChangePasscodeSecure("pass-two-5678", done) }); err != nil {
		t.Fatalf("ChangePasscodeSecure: %v", err)
	}
	if got := uistate.LoadWebSearchKey(); got != "legacy-search-key" {
		t.Fatalf("after change passcode: LoadWebSearchKey = %q", got)
	}
	if err := awaitSecureAction(browserstore.DisableAppLockSecure); err != nil {
		t.Fatalf("DisableAppLockSecure: %v", err)
	}
	if got := uistate.LoadWebSearchKey(); got != "legacy-search-key" {
		t.Fatalf("after disable lock: LoadWebSearchKey = %q", got)
	}
}
