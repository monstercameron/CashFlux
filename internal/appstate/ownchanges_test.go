// SPDX-License-Identifier: MIT

package appstate

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
)

func quoted(value string) json.RawMessage {
	out, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return out
}

// Every change that writes the values of a device is made in a real household and read back, so that the
// test sees changes as they are captured.
func TestChangesForOthersHaveNothingOfTheDevice(t *testing.T) {
	a, _ := connected(t, "money", "made-up-code")
	since, err := a.Store().ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	settings := a.Settings()
	settings.OpenAIBaseURL = "https://ai-other.example.test"
	light := `{"theme":"light","serverUrl":"https://money.example.test","serverToken":"made-up-code"}`
	for _, err := range []error{
		a.Store().SetSettingKV(searchKey, "search-other"),
		a.Store().SetKV(searchKey, "search-other"),
		a.Store().SetKV("cashflux:credvault", "vault-other"),
		a.Store().SetSettingKV(prefs.StorageKey, light),
		a.Store().SetSettingKV("cashflux:language", "de"),
		a.PutSettings(settings),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	changes := changesSince(t, a, since)
	if len(changes) < 6 {
		t.Fatalf("the household has captured %d changes", len(changes))
	}
	got := ChangesForOthers(changes)
	sent, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"made-up-code", "example.test", "search-other", "vault-other", searchKey} {
		if bytes.Contains(sent, []byte(secret)) {
			t.Errorf("%q is sent: %s", secret, sent)
		}
	}
	names := make(map[string]string)
	for _, c := range got {
		names[c.ID] = string(c.After)
	}
	want := map[string]string{prefs.StorageKey: string(quoted(`{"theme":"light"}`)), "cashflux:language": `"de"`}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("sent %v, want %v", names, want)
	}
	if again := ChangesForOthers(got); !reflect.DeepEqual(again, got) {
		t.Errorf("the second time it is %v", again)
	}
}

func TestChangesForOthers(t *testing.T) {
	const table = "settingskv"
	with, without := quoted(`{"theme":"dark","serverToken":"made-up"}`), quoted(`{"theme":"dark"}`)
	for name, c := range map[string]struct {
		change store.RecordChange
		want   []store.RecordChange
	}{
		"only the connection": {change: store.RecordChange{Table: table, ID: prefs.StorageKey, Before: without, After: with}},
		"first preferences": {store.RecordChange{Table: table, ID: prefs.StorageKey, After: with},
			[]store.RecordChange{{Table: table, ID: prefs.StorageKey, After: without}}},
		"preferences removed": {store.RecordChange{Table: table, ID: prefs.StorageKey, Before: with},
			[]store.RecordChange{{Table: table, ID: prefs.StorageKey, Before: without}}},
		"unreadable ones removed": {store.RecordChange{Table: table, ID: prefs.StorageKey, Before: quoted("{made-up")},
			[]store.RecordChange{{Table: table, ID: prefs.StorageKey}}},
		"unreadable preferences": {change: store.RecordChange{Table: table, ID: prefs.StorageKey, Before: without, After: quoted("{made-up")}},
		"no text":                {change: store.RecordChange{Table: table, ID: prefs.StorageKey, After: json.RawMessage("1")}},
		"unreadable settings":    {change: store.RecordChange{Table: "settings", ID: "app", After: json.RawMessage("1")}},
		"value removed":          {change: store.RecordChange{Table: table, ID: searchKey, Before: quoted("made-up")}},
		"record of that name": {store.RecordChange{Table: "accounts", ID: searchKey, After: json.RawMessage(`{"id":"a"}`)},
			[]store.RecordChange{{Table: "accounts", ID: searchKey, After: json.RawMessage(`{"id":"a"}`)}}},
	} {
		if got := ChangesForOthers([]store.RecordChange{c.change}); len(got) != len(c.want) || len(got) > 0 && !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %s", name, got)
		}
	}
}

// The changes of another device neither connect this one nor sign it out, and what it has of its own
// stays, whatever the changes have in them.
func TestChangesForHereKeepWhatBelongsToTheDevice(t *testing.T) {
	theirs := quoted(`{"theme":"light","serverUrl":"https://theirs.example.test","serverToken":"their-code"}`)
	settings, err := json.Marshal(store.Settings{BaseCurrency: "CHF", OpenAIKey: "key-their-code", OpenAIBaseURL: "https://theirs.example.test"})
	if err != nil {
		t.Fatal(err)
	}
	apply := func(a *App, changes ...store.RecordChange) store.Dataset {
		t.Helper()
		changes, err := a.ChangesForHere(changes)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.Store().ReplayChanges(changes); err != nil {
			t.Fatal(err)
		}
		now, err := a.Store().Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		return now
	}
	all := []store.RecordChange{
		{Table: "settingskv", ID: prefs.StorageKey, After: theirs},
		{Table: "appkv", ID: prefs.StorageKey, After: theirs},
		{Table: "settingskv", ID: searchKey, After: quoted("search-their-code")},
		{Table: "appkv", ID: "cashflux:credvault"},
		{Table: "settingskv", ID: "cashflux:language", After: quoted("de")},
		{Table: "settings", ID: settingsID(t), After: settings},
	}

	a, _ := connected(t, "mine", "my-code")
	now := apply(a, all...)
	if got := preferencesOf(t, a); got.ServerURL != "https://mine.example.test" || got.ServerToken != "my-code" || got.Theme != prefs.ThemeLight {
		t.Errorf("the preferences are %+v", got)
	}
	if now.SettingsKV[searchKey] != "search-my-code" || now.KV["cashflux:credvault"] != "vault-my-code" || now.SettingsKV["cashflux:language"] != "de" {
		t.Errorf("the values are %v %v", now.KV, now.SettingsKV)
	}
	if now.Settings.BaseCurrency != "CHF" || now.Settings.OpenAIBaseURL != "https://ai-mine.example.test" || now.Settings.OpenAIKey != "key-my-code" {
		t.Errorf("the currency is %q and the AI service %q", now.Settings.BaseCurrency, now.Settings.OpenAIBaseURL)
	}

	fresh, err := New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	now = apply(fresh, all...)
	if raw, err := store.Export(now); err != nil || bytes.Contains(raw, []byte("their-code")) || bytes.Contains(raw, []byte("theirs.example.test")) {
		t.Errorf("a new device has something of the other one, %v: %s", err, raw)
	}

	// Removed preferences and ones that nobody can read.
	now = apply(a, store.RecordChange{Table: "settingskv", ID: prefs.StorageKey, After: quoted("{their-code")})
	if got := preferencesOf(t, a); got.Theme != prefs.ThemeLight {
		t.Errorf("unreadable preferences took the place of %+v: %v", got, now.SettingsKV)
	}
	apply(a, store.RecordChange{Table: "settingskv", ID: prefs.StorageKey})
	if got := preferencesOf(t, a); got.ServerToken != "my-code" || got.Theme != "" {
		t.Errorf("after removing them the preferences are %+v", got)
	}
	now = apply(fresh, store.RecordChange{Table: "settingskv", ID: prefs.StorageKey})
	if _, there := now.SettingsKV[prefs.StorageKey]; there {
		t.Errorf("the preferences are still there: %v", now.SettingsKV)
	}
}

// changesSince returns what the household captured after a cursor.
func changesSince(t *testing.T, a *App, since uint64) []store.RecordChange {
	t.Helper()
	until, err := a.Store().ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	page, err := a.Store().CaptureChanges(since, until, 1000)
	if err != nil {
		t.Fatal(err)
	}
	return page.Changes
}

// settingsID returns the ID under which a household keeps its settings.
func settingsID(t *testing.T) string {
	t.Helper()
	a, err := New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	since, err := a.Store().ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	if err := a.PutSettings(store.Settings{BaseCurrency: "JPY"}); err != nil {
		t.Fatal(err)
	}
	changes := changesSince(t, a, since)
	for _, c := range changes {
		if c.Table == "settings" {
			return c.ID
		}
	}
	t.Fatalf("the settings are not among the changes %v", changes)
	return ""
}
