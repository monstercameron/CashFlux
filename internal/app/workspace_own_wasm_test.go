// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
)

// TestImportWorkspaceKeepsDeviceConnectionAndChoices verifies that importing a
// workspace file preserves this device's server connection, connection/AI
// choices, and AI service address while refusing any device values from the file.
func TestImportWorkspaceKeepsDeviceConnectionAndChoices(t *testing.T) {
	isolateDurableGlobals(t)
	solp22Journal(t)

	const (
		myPrefsRaw = `{"theme":"light","serverUrl":"https://mine.example.test","serverToken":"CF827-MINE-TOKEN","serverCsrf":"CF827-MINE-CSRF","serverMode":"self-hosted","connectionSegment":"remote","backendDisabled":false,"aiDisabled":true,"aiProxyDisabled":true,"rememberAiKey":true}`
		myAIURL    = "https://ai-mine.example.test"
		theirPrefs = `{"theme":"dark","serverUrl":"https://theirs.example.test","serverToken":"CF827-THEIRS-TOKEN","serverCsrf":"CF827-THEIRS-CSRF","serverMode":"local","connectionSegment":"local","backendDisabled":true,"aiDisabled":false,"aiProxyDisabled":false,"rememberAiKey":false}`
		theirAIURL = "https://ai-theirs.example.test"
	)

	mine := store.EmptyDataset()
	mine.Settings.OpenAIBaseURL = myAIURL
	mine.SettingsKV = map[string]string{prefsKey: myPrefsRaw}
	if err := appstate.Default.Store().Load(mine); err != nil {
		t.Fatal(err)
	}
	solp22Batch(t, map[string]string{prefsKey: myPrefsRaw}, nil)
	t.Cleanup(func() {
		solp22Batch(t, map[string]string{prefsKey: ""}, nil)
		blobs := map[string]string{}
		for _, key := range browserstore.Keys() {
			if strings.HasPrefix(key, wsBlobPrefix) {
				blobs[key] = ""
			}
		}
		if len(blobs) > 0 {
			solp22Batch(t, blobs, nil)
		}
	})

	theirs := store.EmptyDataset()
	theirs.Settings.BaseCurrency = "EUR"
	theirs.Settings.OpenAIKey = "CF827-THEIRS-OPENAI-KEY"
	theirs.Settings.OpenAIBaseURL = theirAIURL
	theirs.KV = map[string]string{prefsKey: theirPrefs, "cashflux:credvault": "CF827-THEIRS-VAULT"}
	theirs.SettingsKV = map[string]string{prefsKey: theirPrefs, "cashflux:websearch-key": "CF827-THEIRS-SEARCH"}
	theirRaw, err := store.Export(theirs)
	if err != nil {
		t.Fatal(err)
	}
	file, err := json.Marshal(wsExport{
		Version: wsExportVersion,
		Name:    "Incoming",
		Bundle: map[string]string{
			datasetStoreKey: string(theirRaw),
			prefsKey:        theirPrefs,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	reloads := onReload(t)
	if !importWorkspace(file) {
		t.Fatal("importWorkspace refused a valid workspace file")
	}
	select {
	case <-reloads:
	case <-time.After(30 * time.Second):
		t.Fatal("importWorkspace did not reload")
	}
	browserstore.Barrier()

	gotPrefsRaw := lsGet(prefsKey)
	if strings.Contains(gotPrefsRaw, "CF827-THEIRS") || strings.Contains(gotPrefsRaw, "theirs.example.test") {
		t.Fatalf("page prefs contain incoming device values: %s", gotPrefsRaw)
	}
	var gotPrefs prefs.Prefs
	if err := json.Unmarshal([]byte(gotPrefsRaw), &gotPrefs); err != nil {
		t.Fatalf("unmarshal page prefs %q: %v", gotPrefsRaw, err)
	}
	if gotPrefs.ServerURL != "https://mine.example.test" || gotPrefs.ServerToken != "CF827-MINE-TOKEN" || gotPrefs.ServerCSRF != "CF827-MINE-CSRF" {
		t.Errorf("page prefs lost server connection: %+v", gotPrefs)
	}
	if gotPrefs.ServerMode != prefs.ServerSelfHosted || gotPrefs.ConnectionSegment != prefs.ConnectionRemote || gotPrefs.BackendDisabled || !gotPrefs.AIDisabled || !gotPrefs.AIProxyDisabled || !gotPrefs.RememberAIKey {
		t.Errorf("page prefs lost device choices: %+v", gotPrefs)
	}
	if gotPrefs.Theme != prefs.ThemeDark {
		t.Errorf("page prefs lost imported theme: %+v", gotPrefs)
	}

	openRaw, _, err := materializeLocalDataset()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(openRaw, "CF827-THEIRS") || strings.Contains(openRaw, "theirs.example.test") {
		t.Fatalf("imported dataset contains incoming device values: %s", openRaw)
	}
	openDS, err := store.Import([]byte(openRaw))
	if err != nil {
		t.Fatal(err)
	}
	if openDS.Settings.BaseCurrency != "EUR" {
		t.Errorf("imported dataset baseCurrency = %q, want EUR", openDS.Settings.BaseCurrency)
	}
	if openDS.Settings.OpenAIBaseURL != myAIURL {
		t.Errorf("imported dataset openAiBaseUrl = %q, want %q", openDS.Settings.OpenAIBaseURL, myAIURL)
	}
}

// TestLoadV2ArchiveDownloadOmitsDeviceOnlyValues verifies that conflict archive
// downloads remove device-only values even when an earlier version stored them.
func TestLoadV2ArchiveDownloadOmitsDeviceOnlyValues(t *testing.T) {
	isolateDurableGlobals(t)
	scope := conflictcheckpoint.Scope{ServerID: "srv-827", AccountID: "acct-827", WorkspaceID: "ws-827"}
	const archiveID = "arch-827"
	rawPrefs := `{"theme":"dark","serverUrl":"https://archive.example.test","serverToken":"CF827-ARCH-TOKEN","serverCsrf":"CF827-ARCH-CSRF"}`
	ds := store.EmptyDataset()
	ds.Settings.OpenAIKey = "CF827-ARCH-KEY"
	ds.Settings.OpenAIBaseURL = "https://ai-archive.example.test"
	ds.KV = map[string]string{prefsKey: rawPrefs, "cashflux:credvault": "CF827-ARCH-VAULT"}
	ds.SettingsKV = map[string]string{prefsKey: rawPrefs, "cashflux:websearch-key": "CF827-ARCH-SEARCH"}
	dirty, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(v2ConflictArchive{
		Scope:         scope,
		ID:            archiveID,
		Local:         dirty,
		ServerPreview: dirty,
	})
	if err != nil {
		t.Fatal(err)
	}
	key := v2ArchiveScopeKey(v2ArchiveDataPrefix, scope) + ":" + archiveID
	solp22Batch(t, map[string]string{key: string(payload)}, nil)
	t.Cleanup(func() { solp22Batch(t, map[string]string{key: ""}, nil) })

	for _, server := range []bool{false, true} {
		name, content, ok := loadV2ArchiveDownload(scope, archiveID, server)
		if !ok || name == "" || len(content) == 0 {
			t.Fatalf("loadV2ArchiveDownload(server=%v) = (%q, %d bytes, %v)", server, name, len(content), ok)
		}
		for _, marker := range []string{"CF827-ARCH", "archive.example.test"} {
			if strings.Contains(string(content), marker) {
				t.Errorf("%s leaked %q: %s", name, marker, content)
			}
		}
		if !strings.Contains(string(content), "dark") {
			t.Errorf("%s dropped theme preference: %s", name, content)
		}
	}
}
