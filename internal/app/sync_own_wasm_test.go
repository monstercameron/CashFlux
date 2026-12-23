// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Changes from another device leave the connection and the other values of this one alone.
func TestChangesOfOthersKeepTheValuesOfTheDevice(t *testing.T) {
	fixpullFixture(t)
	app := fixpullImportApp(t)
	datasetMyGen = readDatasetGen()
	const search = "cashflux:websearch-key"
	mine := `{"theme":"dark","serverUrl":"https://fixpull.test","serverToken":"fixpull-token"}`
	if err := app.Store().SetSettingKV(prefsKey, mine); err != nil {
		t.Fatal(err)
	}
	if err := app.Store().SetSettingKV(search, "mine"); err != nil {
		t.Fatal(err)
	}
	theirs, err := json.Marshal(`{"theme":"light","serverUrl":"https://theirs.example.test","serverToken":"theirs"}`)
	if err != nil {
		t.Fatal(err)
	}
	adapter := v2LocalDatasetAdapter{scope: conflictcheckpoint.Scope{ServerID: "fixpull-server", AccountID: "fixpull-account", WorkspaceID: "fixpull-workspace"}}
	if err := adapter.ApplyRemoteChanges([]store.RecordChange{
		{Table: "settingskv", ID: prefsKey, After: theirs},
		{Table: "settingskv", ID: search, After: json.RawMessage(`"theirs"`)},
	}, nil); err != nil {
		t.Fatal(err)
	}
	now, err := app.Store().Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	got := now.SettingsKV[prefsKey]
	if strings.Contains(got, "theirs") || !strings.Contains(got, "fixpull-token") || !strings.Contains(got, "light") || now.SettingsKV[search] != "mine" {
		t.Errorf("the preferences are %s and the other value is %q", got, now.SettingsKV[search])
	}
}
