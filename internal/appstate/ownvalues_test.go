// SPDX-License-Identifier: MIT

package appstate

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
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
	// What the device saves for itself has its connection and AI URL, without the AI or web-search keys.
	own, err := a.ExportJSONRedacted()
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{`"serverToken\":\"made-up-code`, "vault-made-up-code", "ai-money.example.test"} {
		if !bytes.Contains(own, []byte(value)) {
			t.Errorf("the device has not saved %s for itself", value)
		}
	}
	if bytes.Contains(own, []byte("search-made-up-code")) {
		t.Errorf("ExportJSONRedacted kept legacy web-search key")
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
		if err := a.SetSettingKV(prefs.StorageKey, strings.TrimSuffix(connection("mine", "my-code"), "}")+`,"aiDisabled":true}`); err != nil {
			t.Fatal(err)
		}
		if err := load(a); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := preferencesOf(t, a); !got.AIDisabled || got.ServerURL != "https://mine.example.test" || got.ServerToken != "my-code" || got.ServerCSRF != "csrf-my-code" {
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
	}{"connected": {here, true}, "new": {nil, false}, "damaged": {[]byte("{"), false}} {
		got, err := DatasetFromFile(file, c.here)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if bytes.Contains(got, []byte("their-code")) || bytes.Contains(got, []byte("my-code")) != c.code {
			t.Errorf("%s: %s", name, got)
		}
	}
	if _, err := DatasetFromFile([]byte("{"), here); err == nil {
		t.Error("a damaged file was accepted")
	}
}

// A start reads what the device saved for itself into an app that knows nothing yet. Its AI service, its
// server and its answer to AI have to be there afterwards.
func TestAStartKeepsTheValuesOfTheDevice(t *testing.T) {
	before, _ := connected(t, "mine", "my-code")
	if err := before.SetSettingKV(prefs.StorageKey, strings.TrimSuffix(connection("mine", "my-code"), "}")+`,"aiDisabled":true}`); err != nil {
		t.Fatal(err)
	}
	saved, err := before.ExportJSONRedacted()
	if err != nil {
		t.Fatal(err)
	}
	for name, open := range map[string]func(*App) error{
		"as saved": func(a *App) error { return a.ImportJSON(saved) },
		"read before": func(a *App) error {
			parsed, err := ParseDataset(saved)
			if err != nil {
				return err
			}
			return a.ImportParsedDataset(parsed)
		},
		"another workspace": func(a *App) error { return a.OpenJSON(saved) },
	} {
		after, err := New(nil, false)
		if err != nil {
			t.Fatal(err)
		}
		if err := open(after); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := after.Settings().OpenAIBaseURL; got != "https://ai-mine.example.test" {
			t.Errorf("%s: the AI service is %q", name, got)
		}
		if got := preferencesOf(t, after); got.ServerURL != "https://mine.example.test" || got.ServerToken != "my-code" || !got.AIDisabled {
			t.Errorf("%s: the preferences are %+v", name, got)
		}
	}
}

// ImportJSON, ImportParsedDataset, OpenJSON and OpenJSONAt take the values of the device from the household. So only
// places that read what this device has saved for itself may call them. Whoever adds one here has looked
// where its household comes from.
func TestOnlyWhatTheDeviceSavedIsOpenedAsItsOwn(t *testing.T) {
	own := []string{
		"internal/appstate/appstate.go",    // ImportJSON itself
		"internal/appstate/sandbox_ops.go", // a trial copy of the open household
		"internal/device/dataset.go",       // a household that has the values of the device already
		"internal/device/follow.go",        // a start, and what another window saved
		"internal/device/save.go",          // the open household again, when what sync brought could not be saved
	}
	call := regexp.MustCompile(`\.(ImportParsedDataset|OpenJSON|OpenJSONAt)\(|(?i:app)\.ImportJSON\(`)
	var found []string
	root := filepath.Join("..", "..")
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			text, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if call.Match(text) {
				name, err := filepath.Rel(root, path)
				if err != nil {
					return err
				}
				found = append(found, filepath.ToSlash(name))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	slices.Sort(found)
	if !slices.Equal(found, own) {
		t.Errorf("a household is opened as the device's own in\n%s\nwant\n%s", strings.Join(found, "\n"), strings.Join(own, "\n"))
	}
}

// Another workspace of this device opens with the connection it was put aside with.
func TestOpenJSONBringsTheConnectionBack(t *testing.T) {
	a, _ := connected(t, "mine", "my-code")
	_, other := connected(t, "other", "other-code")
	data, err := store.Export(other)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.OpenJSON(data); err != nil {
		t.Fatal(err)
	}
	if got := preferencesOf(t, a); got.ServerToken != "other-code" || a.Settings().OpenAIKey != "key-my-code" {
		t.Errorf("got %q and the key %q", got.ServerToken, a.Settings().OpenAIKey)
	}
	// One with a rate that cannot be read opens too, and what stood there stays.
	if err := a.OpenJSON([]byte(`{"schemaVersion":2,"settings":{"baseCurrency":"USD","fxRates":{"CHF":"one point one"}}}`)); err != nil {
		t.Fatal(err)
	}
	if got := a.Settings().UnreadRate("CHF"); got != "one point one" {
		t.Errorf("the rate that cannot be read is %q", got)
	}
	if err := a.OpenJSON([]byte("{")); err == nil {
		t.Error("a damaged household was opened")
	}
}

// OpenJSONAt opens a household only over the one that its caller has read.
func TestOpenJSONAtOpensOverWhatWasRead(t *testing.T) {
	a, _ := connected(t, "mine", "my-code")
	_, other := connected(t, "other", "other-code")
	data, err := store.Export(other)
	if err != nil {
		t.Fatal(err)
	}
	read, err := a.Store().ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetSettingKV("cashflux:later", "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.OpenJSONAt(data, read); !errors.Is(err, store.ErrStaleCommit) || preferencesOf(t, a).ServerToken != "my-code" {
		t.Errorf("opened over a change: %v", err)
	}
	if _, err := a.OpenJSONAt([]byte("{"), read); err == nil {
		t.Error("a damaged household was opened")
	}
	if read, err = a.Store().ChangeCursor(); err != nil {
		t.Fatal(err)
	}
	after, err := a.OpenJSONAt(data, read)
	if err != nil {
		t.Fatal(err)
	}
	if now, err := a.Store().ChangeCursor(); err != nil || now != after {
		t.Errorf("the place after it is %d, want %d (%v)", after, now, err)
	}
	if got := preferencesOf(t, a); got.ServerToken != "other-code" || a.Settings().OpenAIKey != "key-my-code" {
		t.Errorf("got %q and the key %q", got.ServerToken, a.Settings().OpenAIKey)
	}
}
