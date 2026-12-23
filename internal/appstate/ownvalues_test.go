// SPDX-License-Identifier: MIT

package appstate

import (
	"bytes"
	"encoding/json"
	"maps"
	"testing"

	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
)

func connection(host, code string) string {
	return `{"theme":"dark","serverUrl":"https://` + host + `.example.test","serverToken":"` + code + `","serverCsrf":"csrf-` + code + `"}`
}

const searchKey = "cashflux:websearch-key"

// connected returns a household with this connection and other values of a device, at both places where
// a version of the app has kept them. All of them end with code.
func connected(t *testing.T, host, code string) (*App, store.Dataset) {
	t.Helper()
	a, err := New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	ds := store.EmptyDataset()
	ds.Settings.OpenAIKey = "key-" + code
	ds.Settings.OpenAIBaseURL = "https://ai-" + host + ".example.test"
	ds.KV = map[string]string{prefs.StorageKey: connection(host, code), searchKey: "search-" + code, "cashflux:credvault": "vault-" + code}
	ds.SettingsKV = map[string]string{prefs.StorageKey: connection(host, code), searchKey: "search-" + code, "cashflux:language": "en"}
	if err := a.Store().Load(ds); err != nil {
		t.Fatal(err)
	}
	return a, ds
}

func preferencesOf(t *testing.T, a *App) prefs.Prefs {
	t.Helper()
	raw, _, err := a.Store().GetSettingKV(prefs.StorageKey)
	if err != nil {
		t.Fatal(err)
	}
	var out prefs.Prefs
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// A file is read by whoever gets it, so the test looks at its bytes and not at what the app reads.
func TestNoFileHasTheConnection(t *testing.T) {
	a, ds := connected(t, "money", "made-up-code")
	saved, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	for name, export := range map[string]func() ([]byte, error){
		"JSON":                 a.ExportJSON,
		"JSON with files":      a.ExportJSONWithBlobs,
		"backup":               a.ExportJSONRedactedWithBlobs,
		"SQLite":               a.ExportSQLite,
		"SQLite, files absent": func() ([]byte, error) { data, _, err := a.ExportSQLiteRecovery(); return data, err },
		"another workspace":    func() ([]byte, error) { return a.CompleteArtifactSnapshot(saved) },
		"saved household":      func() ([]byte, error) { return DatasetForFile(saved) },
	} {
		data, err := export()
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for _, secret := range []string{"made-up-code", "money.example.test", searchKey} {
			if bytes.Contains(data, []byte(secret)) {
				t.Errorf("%s has %q in it", name, secret)
			}
		}
		if !bytes.Contains(data, []byte("dark")) {
			t.Errorf("%s has lost the other preferences", name)
		}
	}
	if got := preferencesOf(t, a); got.ServerToken != "made-up-code" {
		t.Errorf("an export has disconnected the device: %+v", got)
	}
	// What the device saves for itself has all of it, except the key of the AI service.
	own, err := a.ExportJSONRedacted()
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{`"serverToken\":\"made-up-code`, "search-made-up-code", "vault-made-up-code", "ai-money.example.test"} {
		if !bytes.Contains(own, []byte(value)) {
			t.Errorf("the device has not saved %s for itself", value)
		}
	}
}

// What has nothing of the device in it stays as it is, to the byte.
func TestDatasetForFileLeavesTheRestAlone(t *testing.T) {
	for _, data := range []string{`{"transactions":[1,2,3]}`, `{ "settingsState": {"cashflux:prefs":"{\"theme\":\"dark\"}"} }`, `{}`} {
		if got, err := DatasetForFile([]byte(data)); err != nil || string(got) != data {
			t.Errorf("%s became %s, %v", data, got, err)
		}
	}
	if got, err := DatasetForFile([]byte(`{"settingsState":`)); err == nil {
		t.Errorf("half a file became %s", got)
	}
}

// An import changes neither which server the device is connected to nor whether it is.
func TestAnImportKeepsTheConnectionOfTheDevice(t *testing.T) {
	_, theirs := connected(t, "theirs", "their-code")
	asJSON, err := store.Export(theirs)
	if err != nil {
		t.Fatal(err)
	}
	asSQLite, err := serializeSQLiteDataset(theirs)
	if err != nil {
		t.Fatal(err)
	}
	for name, load := range map[string]func(*App) error{
		"JSON":   func(a *App) error { return a.ImportJSONWithBlobs(asJSON) },
		"SQLite": func(a *App) error { return a.ImportSQLite(asSQLite) },
	} {
		a, _ := connected(t, "mine", "my-code")
		if err := load(a); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := preferencesOf(t, a); got.ServerURL != "https://mine.example.test" || got.ServerToken != "my-code" || got.ServerCSRF != "csrf-my-code" {
			t.Errorf("%s: the device is connected to %q with %q", name, got.ServerURL, got.ServerToken)
		}
		now, err := a.Store().Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		if raw, err := store.Export(now); err != nil || bytes.Contains(raw, []byte("their-code")) || bytes.Contains(raw, []byte("theirs.example.test")) {
			t.Errorf("%s: something of the other device is on this one now, %v", name, err)
		}
		if now.KV[searchKey] != "search-my-code" || now.SettingsKV[searchKey] != "search-my-code" || now.KV["cashflux:credvault"] != "vault-my-code" || now.Settings.OpenAIBaseURL != "https://ai-mine.example.test" {
			t.Errorf("%s: the device has lost values of its own: %v %v", name, now.KV, now.SettingsKV)
		}

		fresh, err := New(nil, false)
		if err != nil {
			t.Fatal(err)
		}
		if err := load(fresh); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if data, err := fresh.ExportJSONRedacted(); err != nil || bytes.Contains(data, []byte("their-code")) || bytes.Contains(data, []byte("theirs.example.test")) {
			t.Errorf("%s: a new device has something of the other one, %v", name, err)
		}
		if got := preferencesOf(t, fresh); got.ServerURL != "" || got.ServerToken != "" || got.Theme != prefs.ThemeDark {
			t.Errorf("%s on a new device: %+v", name, got)
		}
	}
}

func TestDatasetFromFile(t *testing.T) {
	_, theirs := connected(t, "theirs", "their-code")
	_, mine := connected(t, "mine", "my-code")
	file, err := store.Export(theirs)
	if err != nil {
		t.Fatal(err)
	}
	here, err := store.Export(mine)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		here []byte
		code bool
		ai   string
	}{
		"connected": {here, true, "https://ai-mine.example.test"},
		"new":       {nil, false, "http://localhost:11434/v1"},
		"damaged":   {[]byte("{"), false, "http://localhost:11434/v1"},
	} {
		got, err := DatasetFromFile(file, c.here, "http://localhost:11434/v1")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if bytes.Contains(got, []byte("their-code")) || bytes.Contains(got, []byte("my-code")) != c.code {
			t.Errorf("%s: %s", name, got)
		}
		if ds, err := store.Import(got); err != nil || ds.Settings.OpenAIBaseURL != c.ai {
			t.Errorf("%s: the AI service is %q, %v", name, ds.Settings.OpenAIBaseURL, err)
		}
	}
	if _, err := DatasetFromFile([]byte("{"), here, ""); err == nil {
		t.Error("a damaged file was accepted")
	}
}

// The device loads what it saved for itself at every start and when it changes the workspace. That brings
// back everything that belongs to it, and the key, which is kept elsewhere, stays.
func TestAStartKeepsEveryValueOfTheDevice(t *testing.T) {
	for name, load := range map[string]func(*App, []byte) error{
		"saved household": (*App).ImportJSON,
		"recovered household": func(a *App, saved []byte) error {
			parsed, err := ParseDataset(saved)
			if err != nil {
				return err
			}
			return a.ImportParsedDataset(parsed)
		},
	} {
		before, _ := connected(t, "mine", "my-code")
		saved, err := before.ExportJSONRedacted()
		if err != nil {
			t.Fatal(err)
		}
		was, err := before.Store().Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		a, _ := connected(t, "other", "other-code") // another workspace was open
		if err := load(a, saved); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		now, err := a.Store().Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		if !maps.Equal(now.KV, was.KV) || !maps.Equal(now.SettingsKV, was.SettingsKV) {
			t.Errorf("%s: the values were %v %v and are %v %v", name, was.KV, was.SettingsKV, now.KV, now.SettingsKV)
		}
		if now.Settings.OpenAIBaseURL != "https://ai-mine.example.test" || now.Settings.OpenAIKey != "key-other-code" {
			t.Errorf("%s: the AI service is %q and the key %q", name, now.Settings.OpenAIBaseURL, now.Settings.OpenAIKey)
		}
	}
}

func TestOfDevice(t *testing.T) {
	for name, want := range map[string]bool{
		"cashflux:credvault": true, "cashflux:member-pins": true, "cashflux:applock": true, "cashflux:websearch-key": true,
		"cashflux:cred:openai": true, "cashflux:cred:refresh:made-up": true,
		"cashflux:webauthn-credid": true, "cashflux:webauthn-salt": true, "cashflux:webauthn-vault": true,
		"cashflux:theme": false, "cashflux:prefs": false, "cashflux:credit-view": false, "": false,
	} {
		if OfDevice(name) != want {
			t.Errorf("%q: want %v", name, want)
		}
	}
}
