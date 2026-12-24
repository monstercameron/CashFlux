// SPDX-License-Identifier: MIT

package device_test

import (
	"bytes"
	"encoding/json"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
)

type deviceDirFixture struct {
	ds      store.Dataset
	prefs   string
	kvKeys  map[string]string
	secrets []string
	all     []string
}

func derivedDeviceKeys() []string {
	seen := map[string]bool{}
	var out []string
	add := func(k string) {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	for _, name := range appstate.OwnNames() {
		add(name)
	}
	for _, group := range appstate.OwnGroups() {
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

func derivedPrefs(t *testing.T, tag, theme string, choiceBool bool) (string, map[string]any, []string, []string) {
	t.Helper()
	kinds := map[string]reflect.Kind{}
	pt := reflect.TypeFor[prefs.Prefs]()
	for i := range pt.NumField() {
		f := pt.Field(i)
		name := strings.Split(f.Tag.Get("json"), ",")[0]
		if name != "" && name != "-" {
			kinds[name] = f.Type.Kind()
		}
	}
	obj := map[string]any{"theme": theme}
	var credMarkers, allMarkers []string
	for _, name := range prefs.Credentials() {
		if kinds[name] == reflect.Bool {
			obj[name] = choiceBool
			continue
		}
		m := "CF827-" + tag + "-CRED-" + name
		obj[name] = m
		credMarkers = append(credMarkers, m)
		allMarkers = append(allMarkers, m)
	}
	for _, name := range prefs.Choices() {
		if kinds[name] == reflect.Bool {
			obj[name] = choiceBool
			continue
		}
		m := "CF827-" + tag + "-CHOICE-" + name
		obj[name] = m
		allMarkers = append(allMarkers, m)
	}
	raw, err := json.Marshal(obj)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw), obj, credMarkers, allMarkers
}

func makeDeviceDirFixture(t *testing.T, tag, accountID, currency, theme string, choiceBool bool) deviceDirFixture {
	t.Helper()
	prefsRaw, _, credMarkers, allPrefs := derivedPrefs(t, tag, theme, choiceBool)
	ds := store.EmptyDataset()
	ds.Accounts = []domain.Account{{
		ID: accountID, Name: accountID, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Currency: currency, Class: domain.ClassAsset, Type: domain.TypeChecking, OpeningBalance: money.New(1000, currency),
	}}
	ds.Transactions = []domain.Transaction{{
		ID: "tx-" + accountID, AccountID: accountID, Desc: "Groceries", Date: time.Date(2026, 3, 12, 0, 0, 0, 0, time.UTC), Amount: money.New(-500, currency),
	}}
	ds.Settings.BaseCurrency = currency
	ds.Settings.OpenAIKey = "CF827-" + tag + "-SETTING-OpenAIKey"
	ds.Settings.OpenAIBaseURL = "https://" + strings.ToLower(tag) + ".ai.example.test"
	secrets := []string{ds.Settings.OpenAIKey, ds.Settings.OpenAIBaseURL}

	kv := make(map[string]string)
	for _, k := range derivedDeviceKeys() {
		m := "CF827-" + tag + "-KV-" + k
		kv[k] = m
		secrets = append(secrets, m)
	}
	ds.KV = make(map[string]string, len(kv)+1)
	ds.SettingsKV = make(map[string]string, len(kv)+1)
	for k, v := range kv {
		ds.KV[k] = v
		ds.SettingsKV[k] = v
	}
	ds.KV[prefs.StorageKey] = prefsRaw
	ds.SettingsKV[prefs.StorageKey] = prefsRaw
	secrets = append(secrets, credMarkers...)
	all := append(append([]string(nil), secrets...), allPrefs...)
	return deviceDirFixture{ds: ds, prefs: prefsRaw, kvKeys: kv, secrets: secrets, all: all}
}

func newDirDevice(t *testing.T, fix deviceDirFixture) (*device.Device, *appstate.App, *drawer) {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	ok(t, err)
	ok(t, app.Store().Load(fix.ds))
	dr := &drawer{values: map[string]string{}}
	dev := device.New(app, device.Options{Drawer: dr, Observers: []kernel.Observer{&counter{}}, AI: &service{}, Version: "1.2.0"})
	return dev, app, dr
}

func assertBytesClean(t *testing.T, label string, data []byte, markers []string) {
	t.Helper()
	for _, m := range markers {
		if bytes.Contains(data, []byte(m)) {
			t.Errorf("%s leaked marker %q", label, m)
		}
	}
}

// TestEveryDeviceOutboundPathOmitsDeviceOnlyValues exercises every file and
// sync export in the new design (internal/device) with markers derived from
// ownvalues.go, connection.go, and atrest.Catalog().
func TestEveryDeviceOutboundPathOmitsDeviceOnlyValues(t *testing.T) {
	fix := makeDeviceDirFixture(t, "DEVOUT", "checking", "USD", "dark", true)
	dev, app, _ := newDirDevice(t, fix)
	ctx := t.Context()

	ok(t, dev.AddBook(ctx, "boat", "Boat"))
	ok(t, app.Store().Load(fix.ds))
	ok(t, dev.OpenBook(ctx, "default"))
	copied := must(t, dev.StartSample)

	files := map[string][]byte{
		"Backup(plain)":      must(t, with(dev.Backup, "")).Data,
		"BookFile":           must(t, with(dev.BookFile, "boat")).Data,
		"CopyFile":           must(t, with(dev.CopyFile, copied.ID)).Data,
		"ExportJSON":         must(t, with(dev.Export, settings.ExportJSON)).Data,
		"ExportSQLite":       must(t, with(dev.Export, settings.ExportSQLite)).Data,
		"ExportTransactions": must(t, with(dev.Export, settings.ExportTransactions)).Data,
		"ExportEmergency":    must(t, with(dev.Export, settings.ExportEmergency)).Data,
		"ExportLook":         must(t, with(dev.Export, settings.ExportLook)).Data,
		"ExportLog":          must(t, with(dev.Export, settings.ExportLog)).Data,
	}
	syncBytes, err := dev.ExportForSync("default")
	ok(t, err)
	files["ExportForSync"] = syncBytes

	// Encrypted backup must decrypt back to clean bytes with no device markers.
	enc := must(t, with(dev.Backup, "correct horse battery"))
	if bytes.Contains(enc.Data, []byte("CF827-DEVOUT")) {
		t.Errorf("Backup(encrypted) leaked raw marker before decryption")
	}

	for name, data := range files {
		assertBytesClean(t, name, data, fix.secrets)
		if name == "ExportSQLite" {
			ds, err := store.ImportSQLiteFile(data)
			ok(t, err)
			decoded, err := store.Export(ds)
			ok(t, err)
			assertBytesClean(t, name+"(decoded)", decoded, fix.secrets)
		}
	}
}

// TestEveryDeviceInboundPathKeepsDeviceOnlyValues checks every import, restore,
// copy rollback, and sync apply path in internal/device with derived markers.
func TestEveryDeviceInboundPathKeepsDeviceOnlyValues(t *testing.T) {
	ctx := t.Context()
	mine := makeDeviceDirFixture(t, "DEVMINE", "mine-acc", "USD", "dark", true)
	theirs := makeDeviceDirFixture(t, "DEVTHEIRS", "theirs-acc", "EUR", "light", false)

	theirsJSON, err := store.Export(theirs.ds)
	ok(t, err)

	scratch, err := store.NewMemory()
	ok(t, err)
	ok(t, scratch.Load(theirs.ds))
	theirsSQLite, err := scratch.SerializeSQLite()
	ok(t, err)
	ok(t, scratch.Close())

	plainBackup, err := backup.MarshalEnvelope(backup.Envelope{
		Datasets:          []string{string(theirsJSON)},
		WorkspaceRegistry: `{"workspaces":[{"id":"default","name":"Default"}],"activeId":"default"}`,
		Appearance:        backup.Appearance{Prefs: theirs.prefs},
	})
	ok(t, err)

	wsFile, err := json.Marshal(map[string]any{
		"version": 1,
		"name":    "Incoming",
		"bundle": map[string]string{
			"cashflux:dataset": string(theirsJSON),
			prefs.StorageKey:   theirs.prefs,
		},
	})
	ok(t, err)

	_, wantPrefsObj, _, _ := derivedPrefs(t, "DEVMINE", "dark", true)
	assertKept := func(t *testing.T, label string, app *appstate.App, wantCurrency string) {
		t.Helper()
		ds, err := app.Store().Snapshot()
		ok(t, err)
		raw, err := store.Export(ds)
		ok(t, err)
		assertBytesClean(t, label, raw, theirs.all)
		if ds.Settings.OpenAIKey != mine.ds.Settings.OpenAIKey {
			t.Errorf("%s OpenAIKey = %q, want %q", label, ds.Settings.OpenAIKey, mine.ds.Settings.OpenAIKey)
		}
		if ds.Settings.OpenAIBaseURL != mine.ds.Settings.OpenAIBaseURL {
			t.Errorf("%s OpenAIBaseURL = %q, want %q", label, ds.Settings.OpenAIBaseURL, mine.ds.Settings.OpenAIBaseURL)
		}
		if ds.Settings.BaseCurrency != wantCurrency {
			t.Errorf("%s BaseCurrency = %q, want %q", label, ds.Settings.BaseCurrency, wantCurrency)
		}
		for k, v := range mine.kvKeys {
			if ds.KV[k] != v || ds.SettingsKV[k] != v {
				t.Errorf("%s key %q lost: KV=%q SettingsKV=%q want=%q", label, k, ds.KV[k], ds.SettingsKV[k], v)
			}
		}
		var gotPrefs map[string]any
		ok(t, json.Unmarshal([]byte(ds.SettingsKV[prefs.StorageKey]), &gotPrefs))
		for _, name := range append(prefs.Credentials(), prefs.Choices()...) {
			if !reflect.DeepEqual(gotPrefs[name], wantPrefsObj[name]) {
				t.Errorf("%s prefs[%q] = %#v, want %#v", label, name, gotPrefs[name], wantPrefsObj[name])
			}
		}
	}

	cases := []struct {
		name string
		run  func(t *testing.T, dev *device.Device, app *appstate.App)
	}{
		{
			name: "Accept(JSON)",
			run: func(t *testing.T, dev *device.Device, app *appstate.App) {
				in, err := dev.Read(ctx, "in.json", theirsJSON, "")
				ok(t, err)
				_, err = dev.Accept(ctx, in.ID)
				ok(t, err)
				assertKept(t, "Accept(JSON)", app, "EUR")
			},
		},
		{
			name: "Accept(SQLite)",
			run: func(t *testing.T, dev *device.Device, app *appstate.App) {
				in, err := dev.Read(ctx, "in.sqlite", theirsSQLite, "")
				ok(t, err)
				_, err = dev.Accept(ctx, in.ID)
				ok(t, err)
				assertKept(t, "Accept(SQLite)", app, "EUR")
			},
		},
		{
			name: "Accept(Backup)",
			run: func(t *testing.T, dev *device.Device, app *appstate.App) {
				in, err := dev.Read(ctx, "backup.json", plainBackup, "")
				ok(t, err)
				_, err = dev.Accept(ctx, in.ID)
				ok(t, err)
				assertKept(t, "Accept(Backup)", app, "EUR")
			},
		},
		{
			name: "Accept(Workspace)",
			run: func(t *testing.T, dev *device.Device, app *appstate.App) {
				in, err := dev.Read(ctx, "ws.json", wsFile, "")
				ok(t, err)
				_, err = dev.Accept(ctx, in.ID)
				ok(t, err)
				assertKept(t, "Accept(Workspace)", app, "EUR")
			},
		},
		{
			name: "GoBack(open)",
			run: func(t *testing.T, dev *device.Device, app *appstate.App) {
				ok(t, dev.KeepSyncCopies(ctx, theirsJSON, theirsJSON))
				safety := must(t, dev.Safety)
				_, err := dev.GoBack(ctx, safety.Copies[0].ID)
				ok(t, err)
				assertKept(t, "GoBack(open)", app, "EUR")
			},
		},
		{
			name: "ApplySync(snapshot)",
			run: func(t *testing.T, dev *device.Device, app *appstate.App) {
				_, err := dev.Save(ctx)
				ok(t, err)
				err = dev.ApplySync(ctx, "default", nil, func() error {
					return app.ImportJSONWithBlobs(theirsJSON)
				})
				ok(t, err)
				assertKept(t, "ApplySync(snapshot)", app, "EUR")
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dev, app, _ := newDirDevice(t, mine)
			tc.run(t, dev, app)
		})
	}
}
