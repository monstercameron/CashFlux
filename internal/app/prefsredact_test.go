// SPDX-License-Identifier: MIT

// Native unit tests for the connection-credential stripping applied to every
// workspace bundle that leaves this device (prefsredact.go).
package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/store"
)

func TestOutgoingDatasetStripsDeviceCredentials(t *testing.T) {
	ds := store.EmptyDataset()
	ds.Settings.OpenAIKey = "sk-legacy-device-secret"
	ds.SettingsKV = map[string]string{prefsStoreKey: `{"weekStart":"monday","serverToken":"access-secret"}`}
	if !stripDatasetDeviceSecrets(&ds) {
		t.Fatal("credential cleanup did not mark the dataset changed")
	}
	data, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "sk-legacy-device-secret") || strings.Contains(string(data), "access-secret") {
		t.Fatal("outgoing dataset contains a device credential")
	}
	if !strings.Contains(string(data), "weekStart") {
		t.Fatal("outgoing dataset lost non-secret preferences")
	}
	if stripDatasetDeviceSecrets(&ds) {
		t.Fatal("credential cleanup is not idempotent")
	}
}

// A workspace export is a file the user downloads and shares. cashflux:prefs is
// one of perWorkspaceKeys, so it was bundled in verbatim — carrying a live
// access token in plain text, while wsExport's own comment claimed the envelope
// "carries no secrets".
func TestStripConnectionPrefsRemovesCredentials(t *testing.T) {
	bundle := map[string]string{
		"cashflux:dataset": `{"transactions":[]}`,
		prefsStoreKey: `{"theme":"dark","weekStart":1,"serverUrl":"https://budget.example",` +
			`"serverToken":"eyJhbGciOiJIUzI1NiJ9.live-access-token","serverCsrf":"csrf-secret"}`,
	}
	out := stripConnectionPrefs(bundle)

	raw := out[prefsStoreKey]
	for _, secret := range []string{"live-access-token", "csrf-secret", "budget.example"} {
		if strings.Contains(raw, secret) {
			t.Fatalf("stripped prefs still contain %q: %s", secret, raw)
		}
	}
	var fields map[string]any
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		t.Fatalf("stripped prefs are not valid JSON: %v", err)
	}
	for _, key := range connectionPrefKeys {
		if _, present := fields[key]; present {
			t.Fatalf("connection field %q survived", key)
		}
	}
}

// Losing a user's settings to a security fix would be its own bug, so
// everything that is not a connection field must come through untouched —
// including preferences this package has never heard of.
func TestStripConnectionPrefsKeepsEverythingElse(t *testing.T) {
	bundle := map[string]string{
		"cashflux:dataset": `{"transactions":[1,2,3]}`,
		"cashflux:layout":  `{"tiles":["a","b"]}`,
		prefsStoreKey: `{"theme":"dark","weekStart":1,"accent":"#abc","scale":110,` +
			`"serverToken":"secret","someFuturePreference":{"nested":true}}`,
	}
	out := stripConnectionPrefs(bundle)

	if out["cashflux:dataset"] != bundle["cashflux:dataset"] {
		t.Fatal("the dataset was altered")
	}
	if out["cashflux:layout"] != bundle["cashflux:layout"] {
		t.Fatal("the layout was altered")
	}
	var fields map[string]any
	if err := json.Unmarshal([]byte(out[prefsStoreKey]), &fields); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, key := range []string{"theme", "weekStart", "accent", "scale", "someFuturePreference"} {
		if _, present := fields[key]; !present {
			t.Fatalf("preference %q was dropped", key)
		}
	}
	if nested, ok := fields["someFuturePreference"].(map[string]any); !ok || nested["nested"] != true {
		t.Fatalf("an unknown nested preference was not preserved: %#v", fields["someFuturePreference"])
	}
}

// The input is untrusted on the way in as well as out: an older export, or one
// hand-edited to put the fields back, must not inject an endpoint or a bearer
// token into this device.
func TestStripConnectionPrefsEdgeCases(t *testing.T) {
	for _, tc := range []struct {
		name   string
		bundle map[string]string
		check  func(t *testing.T, out map[string]string)
	}{
		{
			name:   "no prefs entry at all",
			bundle: map[string]string{"cashflux:dataset": "{}"},
			check: func(t *testing.T, out map[string]string) {
				if _, present := out[prefsStoreKey]; present {
					t.Fatal("a prefs entry was invented")
				}
				if out["cashflux:dataset"] != "{}" {
					t.Fatal("the dataset was altered")
				}
			},
		},
		{
			name:   "empty prefs entry",
			bundle: map[string]string{prefsStoreKey: ""},
			check: func(t *testing.T, out map[string]string) {
				if out[prefsStoreKey] != "" {
					t.Fatalf("empty prefs became %q", out[prefsStoreKey])
				}
			},
		},
		{
			name:   "unparseable prefs are dropped, never passed through",
			bundle: map[string]string{prefsStoreKey: `{"serverToken":"secret", TRUNCATED`},
			check: func(t *testing.T, out map[string]string) {
				if raw, present := out[prefsStoreKey]; present {
					t.Fatalf("prefs we could not read were kept: %q", raw)
				}
			},
		},
		{
			name:   "a JSON array where prefs should be is dropped",
			bundle: map[string]string{prefsStoreKey: `["serverToken","secret"]`},
			check: func(t *testing.T, out map[string]string) {
				if raw, present := out[prefsStoreKey]; present {
					t.Fatalf("a non-object prefs entry was kept: %q", raw)
				}
			},
		},
		{
			name:   "nil bundle",
			bundle: nil,
			check: func(t *testing.T, out map[string]string) {
				if len(out) != 0 {
					t.Fatalf("nil bundle produced %#v", out)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.check(t, stripConnectionPrefs(tc.bundle))
		})
	}
}

// The caller's own map must not be mutated: exportWorkspace strips a bundle that
// came from bundleCurrent(), and switchWorkspace saves that same shape back into
// this device's storage. Editing in place would strip the LIVE prefs.
func TestStripConnectionPrefsDoesNotMutateItsInput(t *testing.T) {
	original := `{"theme":"dark","serverToken":"live-token"}`
	bundle := map[string]string{prefsStoreKey: original}

	out := stripConnectionPrefs(bundle)

	if bundle[prefsStoreKey] != original {
		t.Fatalf("the caller's bundle was modified: %q", bundle[prefsStoreKey])
	}
	if strings.Contains(out[prefsStoreKey], "live-token") {
		t.Fatal("the returned copy still holds the token")
	}
}

// Stripping twice must be identical to stripping once — export and import both
// apply it, and a round trip through a file goes through both.
func TestStripConnectionPrefsIsIdempotent(t *testing.T) {
	bundle := map[string]string{
		prefsStoreKey: `{"theme":"dark","serverUrl":"https://budget.example","serverToken":"tok"}`,
	}
	once := stripConnectionPrefs(bundle)
	twice := stripConnectionPrefs(once)
	if once[prefsStoreKey] != twice[prefsStoreKey] {
		t.Fatalf("not idempotent:\n once: %s\ntwice: %s", once[prefsStoreKey], twice[prefsStoreKey])
	}
}

// Every field the connection list names must actually be a field prefs
// serializes, or the strip would silently protect nothing. This pins the two
// lists together across a rename.
func TestConnectionPrefKeysMatchPrefsJSONTags(t *testing.T) {
	// Marshalled from a prefs value carrying all three, so the tags come from
	// the real struct rather than from a copy of its field names.
	raw, err := json.Marshal(map[string]string{
		"serverUrl": "u", "serverToken": "t", "serverCsrf": "c",
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, key := range connectionPrefKeys {
		if _, present := fields[key]; !present {
			t.Fatalf("connectionPrefKeys names %q, which is not a serialized prefs field", key)
		}
	}
	if len(connectionPrefKeys) != len(fields) {
		t.Fatalf("connectionPrefKeys = %v, expected exactly the three connection fields", connectionPrefKeys)
	}
}

// The full backup is the file most likely to end up in a sync folder, and it
// carried a live access token in the clear.
func TestStripConnectionPrefsJSON(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
		want func(t *testing.T, got string)
	}{
		{
			name: "credentials removed, settings kept",
			raw:  `{"theme":"dark","serverUrl":"https://budget.example","serverToken":"live","serverCsrf":"csrf"}`,
			want: func(t *testing.T, got string) {
				for _, secret := range []string{"live", "csrf", "budget.example"} {
					if strings.Contains(got, secret) {
						t.Fatalf("still contains %q: %s", secret, got)
					}
				}
				if !strings.Contains(got, "dark") {
					t.Fatalf("theme was dropped: %s", got)
				}
			},
		},
		{
			name: "empty in, empty out",
			raw:  "",
			want: func(t *testing.T, got string) {
				if got != "" {
					t.Fatalf("got %q", got)
				}
			},
		},
		{
			name: "unreadable prefs are dropped, never passed through",
			raw:  `{"serverToken":"live", TRUNCATED`,
			want: func(t *testing.T, got string) {
				if got != "" {
					t.Fatalf("unparseable prefs came through: %q", got)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) { tc.want(t, stripConnectionPrefsJSON(tc.raw)) })
	}
}

func TestStripDatasetConnectionPrefsBeforeUpload(t *testing.T) {
	settings := map[string]string{
		prefsStoreKey:       `{"theme":"dark","serverUrl":"https://private.example","serverToken":"bearer-secret","serverCsrf":"csrf-secret"}`,
		"cashflux:language": "en",
	}
	if !stripDatasetConnectionPrefs(settings) {
		t.Fatal("upload dataset was not marked changed")
	}
	if strings.Contains(settings[prefsStoreKey], "private.example") || strings.Contains(settings[prefsStoreKey], "bearer-secret") || strings.Contains(settings[prefsStoreKey], "csrf-secret") || !strings.Contains(settings[prefsStoreKey], "dark") || settings["cashflux:language"] != "en" {
		t.Fatalf("upload settings were not safely retained: %v", settings)
	}
	if stripDatasetConnectionPrefs(settings) {
		t.Fatal("credential-free settings changed again")
	}
	settings[prefsStoreKey] = `{"serverToken":"bearer-secret",broken`
	if !stripDatasetConnectionPrefs(settings) {
		t.Fatal("malformed preferences were not removed")
	}
	if _, present := settings[prefsStoreKey]; present {
		t.Fatal("malformed preferences still present in upload dataset")
	}
}

// A workspace or a backup from a file must not decide where the AI key of this device is sent.
func TestHouseholdsFromFilesGetTheAIAddressOfTheDevice(t *testing.T) {
	const own = "http://localhost:11434/v1"
	ds := store.EmptyDataset()
	ds.Settings.BaseCurrency = "EUR"
	ds.Settings.OpenAIBaseURL = "https://elsewhere.example/v1"
	raw, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	check := func(name, saved string) {
		t.Helper()
		got, err := store.Import([]byte(saved))
		if err != nil {
			t.Fatal(err)
		}
		if got.Settings.OpenAIBaseURL != own || got.Settings.BaseCurrency != "EUR" {
			t.Errorf("%s: address %q, currency %q", name, got.Settings.OpenAIBaseURL, got.Settings.BaseCurrency)
		}
	}
	bundle := map[string]string{datasetStoreKey: string(raw), "cashflux:theme": "dark", prefsStoreKey: `{"serverUrl":"https://elsewhere.example"}`}
	got, err := workspaceFromFile(bundle, own)
	if err != nil {
		t.Fatal(err)
	}
	check("workspace", got[datasetStoreKey])
	if got["cashflux:theme"] != "dark" || strings.Contains(got[prefsStoreKey], "elsewhere") {
		t.Errorf("%v", got)
	}
	if bundle[datasetStoreKey] != string(raw) {
		t.Error("the file itself was changed")
	}
	all, err := datasetsFromFile([]string{string(raw), string(raw)}, own)
	if err != nil || len(all) != 2 {
		t.Fatalf("%d, %v", len(all), err)
	}
	check("backup, first", all[0])
	check("backup, second", all[1])

	if _, err := workspaceFromFile(map[string]string{datasetStoreKey: "{"}, own); err == nil {
		t.Error("a workspace that cannot be read was taken")
	}
	if _, err := datasetsFromFile([]string{"{"}, own); err == nil {
		t.Error("a backup that cannot be read was taken")
	}
	if got, err := workspaceFromFile(map[string]string{"cashflux:theme": "dark"}, own); err != nil || len(got) != 1 {
		t.Errorf("a workspace without a household: %v, %v", got, err)
	}
}
