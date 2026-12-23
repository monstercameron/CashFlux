// SPDX-License-Identifier: MIT

package appstate

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestWebSearchKeyAndDevicePrefsExcludedFromExportsAndSync(t *testing.T) {
	a, _ := connected(t, "mine", "my-code")
	const secret = "ws-secret-key-999"
	if err := a.SetSettingKV("cashflux:websearch-key", secret); err != nil {
		t.Fatal(err)
	}

	// Outbound exports omit both websearch-key and device connection settings.
	jsonOut, err := a.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}
	blobsOut, err := a.ExportJSONWithBlobs()
	if err != nil {
		t.Fatal(err)
	}
	sqliteOut, err := a.ExportSQLite()
	if err != nil {
		t.Fatal(err)
	}
	for name, raw := range map[string][]byte{"ExportJSON": jsonOut, "ExportJSONWithBlobs": blobsOut, "ExportSQLite": sqliteOut} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Errorf("%s leaked websearch-key", name)
		}
		if bytes.Contains(raw, []byte("my-code")) {
			t.Errorf("%s leaked serverToken", name)
		}
	}

	// ExportJSONRedacted omits transient ShouldNotPersist secrets (including websearch-key)
	// while keeping the device's own server connection and AI base URL for local startup.
	redacted, err := a.ExportJSONRedacted()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(redacted, []byte(secret)) {
		t.Errorf("ExportJSONRedacted leaked websearch-key")
	}
	if !bytes.Contains(redacted, []byte("https://ai-mine.example.test")) || !bytes.Contains(redacted, []byte("my-code")) {
		t.Errorf("ExportJSONRedacted dropped device startup values")
	}

	// Incremental sync filtering drops websearch-key, device credentials, and connection-only pref edits.
	cursorBefore, _, err := a.Store().ChangesSince(0)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetSettingKV("cashflux:websearch-key", "ws-secret-updated"); err != nil {
		t.Fatal(err)
	}
	if err := a.SetSettingKV(prefs.StorageKey, `{"theme":"dark","serverUrl":"https://mine.example.test","serverToken":"my-new-code","serverCsrf":"csrf-2"}`); err != nil {
		t.Fatal(err)
	}
	_, changes, err := a.Store().ChangesSince(cursorBefore)
	if err != nil {
		t.Fatal(err)
	}
	if outbound := ChangesForOthers(changes); len(outbound) != 0 {
		raw, _ := json.Marshal(outbound)
		t.Errorf("device-only key and connection pref edits produced outbound sync changes: %s", raw)
	}

	// Explicit check for direct device-credential keys in settingskv/appkv.
	direct := []store.RecordChange{
		{Table: "settingskv", ID: "cashflux:websearch-key", After: json.RawMessage(`"ws-key"`)},
		{Table: "settingskv", ID: "cashflux:cred:websearch", After: json.RawMessage(`"ws-key"`)},
		{Table: "appkv", ID: "cashflux:cred:openai", After: json.RawMessage(`"ai-key"`)},
	}
	if got := ChangesForOthers(direct); len(got) != 0 {
		t.Errorf("ChangesForOthers did not drop device credential rows: %+v", got)
	}
}
