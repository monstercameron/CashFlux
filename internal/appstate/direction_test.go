// SPDX-License-Identifier: MIT

package appstate

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
)

type deviceFixture struct {
	ds      store.Dataset
	prefs   string
	kvKeys  map[string]string
	secrets []string // unique marker strings that must never appear in outbound outputs
	all     []string // secrets plus choice markers for inbound assertions
}

func deviceOnlyKeys() []string {
	seen := map[string]bool{}
	var out []string
	add := func(k string) {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	for _, name := range OwnNames() {
		add(name)
	}
	for _, group := range OwnGroups() {
		add(group + "cf827")
	}
	for _, entry := range atrest.Catalog() {
		if entry.Class != atrest.ShouldNotPersist {
			continue
		}
		k := "cashflux:" + strings.TrimSuffix(entry.Key, "*")
		if strings.HasSuffix(k, ":") {
			k += "cf827"
		}
		add(k)
	}
	return out
}

func prefsFieldMap(t *testing.T, tag string, boolVal bool, extraTheme string) (string, map[string]any, []string, []string) {
	t.Helper()
	types := map[string]reflect.Kind{}
	pt := reflect.TypeFor[prefs.Prefs]()
	for i := range pt.NumField() {
		f := pt.Field(i)
		jsonName := strings.Split(f.Tag.Get("json"), ",")[0]
		if jsonName != "" && jsonName != "-" {
			types[jsonName] = f.Type.Kind()
		}
	}
	obj := map[string]any{"theme": extraTheme}
	var credMarkers, allMarkers []string
	for _, name := range prefs.Credentials() {
		k, ok := types[name]
		if !ok {
			t.Fatalf("prefs.Credentials() contains %q which is not a field on prefs.Prefs", name)
		}
		if k == reflect.Bool {
			obj[name] = boolVal
			continue
		}
		marker := "CF827-" + tag + "-CRED-" + name
		obj[name] = marker
		credMarkers = append(credMarkers, marker)
		allMarkers = append(allMarkers, marker)
	}
	for _, name := range prefs.Choices() {
		k, ok := types[name]
		if !ok {
			t.Fatalf("prefs.Choices() contains %q which is not a field on prefs.Prefs", name)
		}
		if k == reflect.Bool {
			obj[name] = boolVal
			continue
		}
		marker := "CF827-" + tag + "-CHOICE-" + name
		obj[name] = marker
		allMarkers = append(allMarkers, marker)
	}
	raw, err := json.Marshal(obj)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw), obj, credMarkers, allMarkers
}

func buildDeviceFixture(t *testing.T, tag, currency, theme, lang string, choiceBool bool) deviceFixture {
	t.Helper()
	prefsRaw, _, credMarkers, allPrefsMarkers := prefsFieldMap(t, tag, choiceBool, theme)
	ds := store.EmptyDataset()
	ds.Settings.BaseCurrency = currency

	// Populate every field declared in ownParts.Settings and assert none were missed.
	st := reflect.TypeFor[ownParts]().Field(0).Type
	sv := reflect.ValueOf(&ds.Settings).Elem()
	var secrets []string
	for i := range st.NumField() {
		f := st.Field(i)
		df := sv.FieldByName(f.Name)
		if !df.IsValid() || !df.CanSet() || df.Kind() != reflect.String {
			t.Fatalf("ownParts.Settings.%s has no matching settable string field on store.Settings", f.Name)
		}
		marker := "CF827-" + tag + "-SETTING-" + f.Name
		df.SetString(marker)
		secrets = append(secrets, marker)
	}

	kv := make(map[string]string)
	for _, key := range deviceOnlyKeys() {
		marker := "CF827-" + tag + "-KV-" + key
		kv[key] = marker
		secrets = append(secrets, marker)
	}
	ds.KV = make(map[string]string, len(kv)+1)
	ds.SettingsKV = make(map[string]string, len(kv)+2)
	for k, v := range kv {
		ds.KV[k] = v
		ds.SettingsKV[k] = v
	}
	ds.KV[prefs.StorageKey] = prefsRaw
	ds.SettingsKV[prefs.StorageKey] = prefsRaw
	ds.SettingsKV["cashflux:language"] = lang

	secrets = append(secrets, credMarkers...)
	all := append(append([]string(nil), secrets...), allPrefsMarkers...)
	return deviceFixture{ds: ds, prefs: prefsRaw, kvKeys: kv, secrets: secrets, all: all}
}

func assertNoMarkers(t *testing.T, label string, data []byte, markers []string) {
	t.Helper()
	for _, m := range markers {
		if bytes.Contains(data, []byte(m)) {
			t.Errorf("%s leaked marker %q", label, m)
		}
	}
}

// TestEveryOutboundPathOmitsDeviceOnlyValues fills every device-only value
// derived from ownvalues.go, connection.go, and atrest.Catalog() with unique
// markers and scans the complete output of every outbound appstate path.
func TestEveryOutboundPathOmitsDeviceOnlyValues(t *testing.T) {
	fix := buildDeviceFixture(t, "OUT", "USD", "dark", "en", true)
	a, err := New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.store.Load(fix.ds); err != nil {
		t.Fatal(err)
	}
	saved, err := store.Export(fix.ds)
	if err != nil {
		t.Fatal(err)
	}

	bundle := map[string]string{
		"cashflux:dataset": string(saved),
		prefs.StorageKey:   fix.prefs,
		"cashflux:theme":   "dark",
	}
	for k, v := range fix.kvKeys {
		bundle[k] = v
	}

	cases := []struct {
		name     string
		fn       func() ([]byte, error)
		isSQLite bool
		keepSent string
		keepLang bool
	}{
		{name: "ExportJSON", fn: a.ExportJSON, keepSent: "dark", keepLang: true},
		{name: "ExportJSONWithBlobs", fn: a.ExportJSONWithBlobs, keepSent: "dark", keepLang: true},
		{name: "ExportJSONRedactedWithBlobs", fn: a.ExportJSONRedactedWithBlobs, keepSent: "dark", keepLang: true},
		{name: "ExportSQLite", fn: a.ExportSQLite, isSQLite: true, keepSent: "dark", keepLang: true},
		{name: "ExportSQLiteWithResolver", fn: func() ([]byte, error) { return a.ExportSQLiteWithResolver(nil) }, isSQLite: true, keepSent: "dark", keepLang: true},
		{name: "ExportSQLiteRecovery", fn: func() ([]byte, error) { d, _, e := a.ExportSQLiteRecovery(); return d, e }, isSQLite: true, keepSent: "dark", keepLang: true},
		{name: "CompleteArtifactSnapshot", fn: func() ([]byte, error) { return a.CompleteArtifactSnapshot(saved) }, keepSent: "dark", keepLang: true},
		{name: "DatasetForFile", fn: func() ([]byte, error) { return DatasetForFile(saved) }, keepSent: "dark", keepLang: true},
		{
			name: "ValuesForFile",
			fn: func() ([]byte, error) {
				return json.Marshal(ValuesForFile(bundle, "cashflux:dataset"))
			},
			keepSent: "dark",
			keepLang: true,
		},
		{
			name: "ChangesForOthers",
			fn: func() ([]byte, error) {
				since, err := a.store.ChangeCursor()
				if err != nil {
					return nil, err
				}
				update := buildDeviceFixture(t, "OUT2", "EUR", "light", "de", false)
				for k, v := range update.kvKeys {
					if err := a.store.SetKV(k, v); err != nil {
						return nil, err
					}
					if err := a.store.SetSettingKV(k, v); err != nil {
						return nil, err
					}
				}
				if err := a.store.SetKV(prefs.StorageKey, update.prefs); err != nil {
					return nil, err
				}
				if err := a.store.SetSettingKV(prefs.StorageKey, update.prefs); err != nil {
					return nil, err
				}
				if err := a.store.SetSettingKV("cashflux:language", "de"); err != nil {
					return nil, err
				}
				if err := a.PutSettings(update.ds.Settings); err != nil {
					return nil, err
				}
				_, changes, err := a.store.ChangesSince(since)
				if err != nil {
					return nil, err
				}
				out := ChangesForOthers(changes)
				data, err := json.Marshal(out)
				if err != nil {
					return nil, err
				}
				assertNoMarkers(t, "ChangesForOthers(OUT2)", data, update.secrets)
				return data, nil
			},
			keepSent: "light",
			keepLang: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, err := tc.fn()
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			assertNoMarkers(t, tc.name, data, fix.secrets)
			check := data
			if tc.isSQLite {
				ds, err := store.ImportSQLiteFile(data)
				if err != nil {
					t.Fatalf("%s re-import SQLite: %v", tc.name, err)
				}
				check, err = store.Export(ds)
				if err != nil {
					t.Fatalf("%s export re-imported SQLite: %v", tc.name, err)
				}
				assertNoMarkers(t, tc.name+" (decoded)", check, fix.secrets)
			}
			if tc.keepSent != "" && !bytes.Contains(check, []byte(tc.keepSent)) {
				t.Errorf("%s dropped household preference %q", tc.name, tc.keepSent)
			}
			if tc.keepLang && !bytes.Contains(check, []byte("cashflux:language")) {
				t.Errorf("%s dropped household language key", tc.name)
			}
		})
	}
}

// TestEveryInboundPathKeepsDeviceOnlyValues fills every device-only value
// (including prefs.Choices()) on both the device and the incoming payload with
// distinct markers and opposite booleans, then verifies every inbound path
// rejects incoming markers and preserves the device's own values.
func TestEveryInboundPathKeepsDeviceOnlyValues(t *testing.T) {
	for _, tcBool := range []struct {
		name       string
		mineBool   bool
		theirsBool bool
	}{
		{name: "mineTrue_theirsFalse", mineBool: true, theirsBool: false},
		{name: "mineFalse_theirsTrue", mineBool: false, theirsBool: true},
	} {
		mine := buildDeviceFixture(t, "MINE", "USD", "dark", "en", tcBool.mineBool)
		theirs := buildDeviceFixture(t, "THEIRS", "EUR", "light", "fr", tcBool.theirsBool)
		mineRaw, err := store.Export(mine.ds)
		if err != nil {
			t.Fatal(err)
		}
		theirsRaw, err := store.Export(theirs.ds)
		if err != nil {
			t.Fatal(err)
		}
		theirsSQLite, err := serializeSQLiteDataset(theirs.ds)
		if err != nil {
			t.Fatal(err)
		}

		// Record the exact Settings row ID and changes from "theirs" for SaveChangesOfOthers*.
		fromApp, err := New(nil, false)
		if err != nil {
			t.Fatal(err)
		}
		since, err := fromApp.store.ChangeCursor()
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range theirs.kvKeys {
			if err := fromApp.store.SetKV(k, v); err != nil {
				t.Fatal(err)
			}
			if err := fromApp.store.SetSettingKV(k, v); err != nil {
				t.Fatal(err)
			}
		}
		if err := fromApp.store.SetKV(prefs.StorageKey, theirs.prefs); err != nil {
			t.Fatal(err)
		}
		if err := fromApp.store.SetSettingKV(prefs.StorageKey, theirs.prefs); err != nil {
			t.Fatal(err)
		}
		if err := fromApp.store.SetSettingKV("cashflux:language", "fr"); err != nil {
			t.Fatal(err)
		}
		if err := fromApp.PutSettings(theirs.ds.Settings); err != nil {
			t.Fatal(err)
		}
		_, incomingChanges, err := fromApp.store.ChangesSince(since)
		if err != nil {
			t.Fatal(err)
		}

		assertKeptPrefs := func(t *testing.T, label, gotPrefsRaw string) {
			t.Helper()
			var got map[string]any
			if err := json.Unmarshal([]byte(gotPrefsRaw), &got); err != nil {
				t.Fatalf("%s invalid prefs JSON %q: %v", label, gotPrefsRaw, err)
			}
			_, wantObj, _, _ := prefsFieldMap(t, "MINE", tcBool.mineBool, "dark")
			for _, name := range append(prefs.Credentials(), prefs.Choices()...) {
				if !reflect.DeepEqual(got[name], wantObj[name]) {
					t.Errorf("%s prefs[%q] = %#v, want %#v", label, name, got[name], wantObj[name])
				}
			}
			if got["theme"] != "light" {
				t.Errorf("%s prefs[theme] = %#v, want light", label, got["theme"])
			}
		}

		assertKeptDataset := func(t *testing.T, label string, ds store.Dataset) {
			t.Helper()
			raw, err := store.Export(ds)
			if err != nil {
				t.Fatal(err)
			}
			assertNoMarkers(t, label, raw, theirs.all)
			if ds.Settings.OpenAIKey != mine.ds.Settings.OpenAIKey {
				t.Errorf("%s OpenAIKey = %q, want %q", label, ds.Settings.OpenAIKey, mine.ds.Settings.OpenAIKey)
			}
			if ds.Settings.OpenAIBaseURL != mine.ds.Settings.OpenAIBaseURL {
				t.Errorf("%s OpenAIBaseURL = %q, want %q", label, ds.Settings.OpenAIBaseURL, mine.ds.Settings.OpenAIBaseURL)
			}
			if ds.Settings.BaseCurrency != "EUR" {
				t.Errorf("%s BaseCurrency = %q, want EUR", label, ds.Settings.BaseCurrency)
			}
			for k, v := range mine.kvKeys {
				if ds.KV[k] != v {
					t.Errorf("%s KV[%q] = %q, want %q", label, k, ds.KV[k], v)
				}
				if ds.SettingsKV[k] != v {
					t.Errorf("%s SettingsKV[%q] = %q, want %q", label, k, ds.SettingsKV[k], v)
				}
			}
			assertKeptPrefs(t, label, ds.SettingsKV[prefs.StorageKey])
		}

		cases := []struct {
			name string
			run  func(t *testing.T, a *App)
		}{
			{
				name: "ImportJSONWithBlobs",
				run: func(t *testing.T, a *App) {
					if err := a.ImportJSONWithBlobs(theirsRaw); err != nil {
						t.Fatal(err)
					}
					ds, err := a.store.Snapshot()
					if err != nil {
						t.Fatal(err)
					}
					assertKeptDataset(t, "ImportJSONWithBlobs", ds)
				},
			},
			{
				name: "ImportJSONWithBlobsAt",
				run: func(t *testing.T, a *App) {
					base, err := a.store.ChangeCursor()
					if err != nil {
						t.Fatal(err)
					}
					if _, err := a.ImportJSONWithBlobsAt(theirsRaw, base); err != nil {
						t.Fatal(err)
					}
					ds, err := a.store.Snapshot()
					if err != nil {
						t.Fatal(err)
					}
					assertKeptDataset(t, "ImportJSONWithBlobsAt", ds)
				},
			},
			{
				name: "ImportFile",
				run: func(t *testing.T, a *App) {
					if err := a.ImportFile(theirsRaw); err != nil {
						t.Fatal(err)
					}
					ds, err := a.store.Snapshot()
					if err != nil {
						t.Fatal(err)
					}
					assertKeptDataset(t, "ImportFile", ds)
				},
			},
			{
				name: "ImportSQLite",
				run: func(t *testing.T, a *App) {
					if err := a.ImportSQLite(theirsSQLite); err != nil {
						t.Fatal(err)
					}
					ds, err := a.store.Snapshot()
					if err != nil {
						t.Fatal(err)
					}
					assertKeptDataset(t, "ImportSQLite", ds)
				},
			},
			{
				name: "DatasetFromFile",
				run: func(t *testing.T, _ *App) {
					got, err := DatasetFromFile(theirsRaw, mineRaw)
					if err != nil {
						t.Fatal(err)
					}
					assertNoMarkers(t, "DatasetFromFile", got, theirs.all)
					ds, err := store.Import(got)
					if err != nil {
						t.Fatal(err)
					}
					assertKeptDataset(t, "DatasetFromFile", ds)
				},
			},
			{
				name: "ValuesFromFileKeeping",
				run: func(t *testing.T, _ *App) {
					bundle := map[string]string{
						"cashflux:dataset": string(theirsRaw),
						prefs.StorageKey:   theirs.prefs,
					}
					for k, v := range theirs.kvKeys {
						bundle[k] = v
					}
					got, err := ValuesFromFileKeeping(bundle, "cashflux:dataset", mine.prefs, mineRaw)
					if err != nil {
						t.Fatal(err)
					}
					encoded, err := json.Marshal(got)
					if err != nil {
						t.Fatal(err)
					}
					assertNoMarkers(t, "ValuesFromFileKeeping", encoded, theirs.all)
					assertKeptPrefs(t, "ValuesFromFileKeeping(prefs)", got[prefs.StorageKey])
					ds, err := store.Import([]byte(got["cashflux:dataset"]))
					if err != nil {
						t.Fatal(err)
					}
					assertKeptDataset(t, "ValuesFromFileKeeping(dataset)", ds)
				},
			},
			{
				name: "BackupAppearance",
				run: func(t *testing.T, _ *App) {
					values, _ := BackupAppearance("", "", "", theirs.prefs, mine.prefs)
					assertNoMarkers(t, "BackupAppearance", []byte(values[prefs.StorageKey]), theirs.all)
					assertKeptPrefs(t, "BackupAppearance", values[prefs.StorageKey])
				},
			},
			{
				name: "SaveChangesOfOthers",
				run: func(t *testing.T, a *App) {
					if err := a.SaveChangesOfOthers(incomingChanges, nil); err != nil {
						t.Fatal(err)
					}
					ds, err := a.store.Snapshot()
					if err != nil {
						t.Fatal(err)
					}
					assertKeptDataset(t, "SaveChangesOfOthers", ds)
				},
			},
			{
				name: "SaveChangesOfOthersAt",
				run: func(t *testing.T, a *App) {
					base, err := a.store.ChangeCursor()
					if err != nil {
						t.Fatal(err)
					}
					if _, err := a.SaveChangesOfOthersAt(incomingChanges, nil, base); err != nil {
						t.Fatal(err)
					}
					ds, err := a.store.Snapshot()
					if err != nil {
						t.Fatal(err)
					}
					assertKeptDataset(t, "SaveChangesOfOthersAt", ds)
				},
			},
		}

		for _, tc := range cases {
			t.Run(tcBool.name+"/"+tc.name, func(t *testing.T) {
				a, err := New(nil, false)
				if err != nil {
					t.Fatal(err)
				}
				if err := a.store.Load(mine.ds); err != nil {
					t.Fatal(err)
				}
				tc.run(t, a)
			})
		}
	}
}
