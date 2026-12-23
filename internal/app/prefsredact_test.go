// SPDX-License-Identifier: MIT

package app

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/store"
)

// household returns a saved household with every value of a device in it, each of them with code.
func household(t *testing.T, currency, code string) string {
	t.Helper()
	ds := store.EmptyDataset()
	ds.Settings.BaseCurrency = currency
	ds.Settings.OpenAIBaseURL = "https://ai-" + code + ".example/v1"
	ds.SettingsKV = map[string]string{
		prefsStoreKey:            `{"theme":"dark","serverUrl":"https://` + code + `.example","serverToken":"` + code + `"}`,
		"cashflux:websearch-key": code,
	}
	raw, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func read(t *testing.T, saved string) store.Dataset {
	t.Helper()
	ds, err := store.Import([]byte(saved))
	if err != nil {
		t.Fatal(err)
	}
	return ds
}

// A workspace from a file must not decide where this device sends its AI key or its household.
func TestAWorkspaceFromAFileGetsTheAIAddressOfTheDevice(t *testing.T) {
	const own = "http://localhost:11434/v1"
	saved := household(t, "EUR", "elsewhere")
	bundle := map[string]string{datasetStoreKey: saved, "cashflux:theme": "dark", prefsStoreKey: `{"weekStart":"monday","serverUrl":"https://elsewhere.example"}`}
	got, err := workspaceFromFile(bundle, own)
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range got {
		if strings.Contains(value, "elsewhere") {
			t.Errorf("%s still has something of the file's device: %s", name, value)
		}
	}
	ds := read(t, got[datasetStoreKey])
	if ds.Settings.OpenAIBaseURL != own || ds.Settings.BaseCurrency != "EUR" || !strings.Contains(ds.SettingsKV[prefsStoreKey], "dark") {
		t.Errorf("address %q, currency %q, preferences %q", ds.Settings.OpenAIBaseURL, ds.Settings.BaseCurrency, ds.SettingsKV[prefsStoreKey])
	}
	if got["cashflux:theme"] != "dark" || !strings.Contains(got[prefsStoreKey], "monday") {
		t.Errorf("the workspace has lost its appearance: %v", got)
	}
	if bundle[datasetStoreKey] != saved {
		t.Error("the file itself was changed")
	}

	if _, err := workspaceFromFile(map[string]string{datasetStoreKey: "{"}, own); err == nil {
		t.Error("a workspace that cannot be read was taken")
	}
	if got, err := workspaceFromFile(map[string]string{"cashflux:theme": "dark"}, own); err != nil || len(got) != 1 {
		t.Errorf("a workspace without a household: %v, %v", got, err)
	}
}

// A backup brings the households back and leaves each workspace of this device connected as it is.
func TestABackupKeepsWhatEachWorkspaceHasOfTheDevice(t *testing.T) {
	const own = "http://localhost:11434/v1"
	file := household(t, "EUR", "elsewhere")
	mine := []string{household(t, "USD", "open"), household(t, "USD", "other"), ""}
	got, err := datasetsFromFile([]string{file, file, file}, func(i int) []byte { return []byte(mine[i]) }, own)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []struct{ address, code string }{
		{"https://ai-open.example/v1", "open"}, {"https://ai-other.example/v1", "other"}, {own, ""},
	} {
		if strings.Contains(got[i], "elsewhere") {
			t.Errorf("%d has something of the file's device: %s", i, got[i])
		}
		ds := read(t, got[i])
		if ds.Settings.OpenAIBaseURL != want.address || ds.Settings.BaseCurrency != "EUR" || ds.SettingsKV["cashflux:websearch-key"] != want.code {
			t.Errorf("%d: address %q, currency %q, values %v", i, ds.Settings.OpenAIBaseURL, ds.Settings.BaseCurrency, ds.SettingsKV)
		}
		preferences := ds.SettingsKV[prefsStoreKey]
		if !strings.Contains(preferences, "dark") || strings.Contains(preferences, "serverToken") != (want.code != "") || !strings.Contains(preferences, want.code) {
			t.Errorf("%d: the preferences are %s", i, preferences)
		}
	}
	if _, err := datasetsFromFile([]string{"{"}, func(int) []byte { return nil }, own); err == nil {
		t.Error("a backup that cannot be read was taken")
	}
}
