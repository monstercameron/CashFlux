// SPDX-License-Identifier: MIT

// Native unit tests for the connection-credential stripping applied to every
// workspace bundle that leaves this device.
package appstate

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestOutgoingDatasetStripsDeviceCredentials(t *testing.T) {
	ds := store.EmptyDataset()
	ds.Settings.OpenAIKey = "sk-legacy-device-secret"
	ds.SettingsKV = map[string]string{prefs.StorageKey: `{"weekStart":"monday","serverToken":"access-secret"}`}
	if !LeaveOut(&ds) {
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
	if LeaveOut(&ds) {
		t.Fatal("credential cleanup is not idempotent")
	}
}

// A workspace export is a file the user downloads and shares. cashflux:prefs is
// one of perWorkspaceKeys, so it was bundled in verbatim — carrying a live
// access token in plain text, while wsExport's own comment claimed the envelope
// "carries no secrets".
func TestValuesForFileRemovesCredentials(t *testing.T) {
	bundle := map[string]string{
		"cashflux:dataset": `{"transactions":[]}`,
		prefs.StorageKey: `{"theme":"dark","weekStart":1,"serverUrl":"https://budget.example",` +
			`"serverToken":"eyJhbGciOiJIUzI1NiJ9.live-access-token","serverCsrf":"csrf-secret"}`,
	}
	out := ValuesForFile(bundle, "cashflux:dataset")

	raw := out[prefs.StorageKey]
	for _, secret := range []string{"live-access-token", "csrf-secret", "budget.example"} {
		if strings.Contains(raw, secret) {
			t.Fatalf("stripped prefs still contain %q: %s", secret, raw)
		}
	}
	var fields map[string]any
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		t.Fatalf("stripped prefs are not valid JSON: %v", err)
	}
	for _, key := range []string{"serverUrl", "serverToken", "serverCsrf"} {
		if _, present := fields[key]; present {
			t.Fatalf("connection field %q survived", key)
		}
	}
}

// Losing a user's settings to a security fix would be its own bug, so
// everything that is not a connection field must come through untouched —
// including preferences this package has never heard of.
func TestValuesForFileKeepsEverythingElse(t *testing.T) {
	bundle := map[string]string{
		"cashflux:dataset": `{"transactions":[1,2,3]}`,
		"cashflux:layout":  `{"tiles":["a","b"]}`,
		prefs.StorageKey: `{"theme":"dark","weekStart":1,"accent":"#abc","scale":110,` +
			`"serverToken":"secret","someFuturePreference":{"nested":true}}`,
	}
	out := ValuesForFile(bundle, "cashflux:dataset")

	if out["cashflux:dataset"] != bundle["cashflux:dataset"] {
		t.Fatal("the dataset was altered")
	}
	if out["cashflux:layout"] != bundle["cashflux:layout"] {
		t.Fatal("the layout was altered")
	}
	var fields map[string]any
	if err := json.Unmarshal([]byte(out[prefs.StorageKey]), &fields); err != nil {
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
func TestValuesForFileEdgeCases(t *testing.T) {
	for _, tc := range []struct {
		name   string
		bundle map[string]string
		check  func(t *testing.T, out map[string]string)
	}{
		{
			name:   "no prefs entry at all",
			bundle: map[string]string{"cashflux:dataset": "{}"},
			check: func(t *testing.T, out map[string]string) {
				if _, present := out[prefs.StorageKey]; present {
					t.Fatal("a prefs entry was invented")
				}
				if out["cashflux:dataset"] != "{}" {
					t.Fatal("the dataset was altered")
				}
			},
		},
		{
			name:   "empty prefs entry",
			bundle: map[string]string{prefs.StorageKey: ""},
			check: func(t *testing.T, out map[string]string) {
				if out[prefs.StorageKey] != "" {
					t.Fatalf("empty prefs became %q", out[prefs.StorageKey])
				}
			},
		},
		{
			name:   "unparseable prefs are dropped, never passed through",
			bundle: map[string]string{prefs.StorageKey: `{"serverToken":"secret", TRUNCATED`},
			check: func(t *testing.T, out map[string]string) {
				if raw, present := out[prefs.StorageKey]; present {
					t.Fatalf("prefs we could not read were kept: %q", raw)
				}
			},
		},
		{
			name:   "a JSON array where prefs should be is dropped",
			bundle: map[string]string{prefs.StorageKey: `["serverToken","secret"]`},
			check: func(t *testing.T, out map[string]string) {
				if raw, present := out[prefs.StorageKey]; present {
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
			tc.check(t, ValuesForFile(tc.bundle, "cashflux:dataset"))
		})
	}
}

// The caller's own map must not be mutated: exportWorkspace strips a bundle that
// came from bundleCurrent(), and switchWorkspace saves that same shape back into
// this device's storage. Editing in place would strip the LIVE prefs.
func TestValuesForFileDoesNotMutateItsInput(t *testing.T) {
	original := `{"theme":"dark","serverToken":"live-token"}`
	bundle := map[string]string{prefs.StorageKey: original}

	out := ValuesForFile(bundle, "cashflux:dataset")

	if bundle[prefs.StorageKey] != original {
		t.Fatalf("the caller's bundle was modified: %q", bundle[prefs.StorageKey])
	}
	if strings.Contains(out[prefs.StorageKey], "live-token") {
		t.Fatal("the returned copy still holds the token")
	}
}

// Stripping twice must be identical to stripping once — export and import both
// apply it, and a round trip through a file goes through both.
func TestValuesForFileIsIdempotent(t *testing.T) {
	bundle := map[string]string{
		prefs.StorageKey: `{"theme":"dark","serverUrl":"https://budget.example","serverToken":"tok"}`,
	}
	once := ValuesForFile(bundle, "cashflux:dataset")
	twice := ValuesForFile(once, "cashflux:dataset")
	if once[prefs.StorageKey] != twice[prefs.StorageKey] {
		t.Fatalf("not idempotent:\n once: %s\ntwice: %s", once[prefs.StorageKey], twice[prefs.StorageKey])
	}
}

// The household in a bundle has preferences of its own, and with them the connection.
func TestValuesForFileCleansTheHousehold(t *testing.T) {
	ds := store.EmptyDataset()
	ds.SettingsKV = map[string]string{prefs.StorageKey: `{"theme":"dark","serverUrl":"https://budget.example","serverToken":"made-up-code"}`}
	data, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	out := ValuesForFile(map[string]string{"cashflux:dataset": string(data)}, "cashflux:dataset")["cashflux:dataset"]
	if strings.Contains(out, "made-up-code") || strings.Contains(out, "budget.example") || !strings.Contains(out, "dark") {
		t.Errorf("got %s", out)
	}
	if out, ok := ValuesForFile(map[string]string{"cashflux:dataset": string(data[:len(data)/2])}, "cashflux:dataset")["cashflux:dataset"]; ok {
		t.Errorf("half a household went into the file: %s", out)
	}
}

// What belongs to this device stays out of an exported workspace, at each place where a version of the
// app has kept it, and out of what is sent.
func TestValuesOfTheDeviceStayOnIt(t *testing.T) {
	const name, value = "cashflux:websearch-key", "made-up-search"
	ds := store.EmptyDataset()
	ds.KV, ds.SettingsKV = map[string]string{name: value}, map[string]string{name: value}
	ds.Settings.OpenAIBaseURL = "https://ai.example.test"
	data, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	bundle := map[string]string{"cashflux:dataset": string(data), name: value, "cashflux:theme": "dark"}
	out, err := json.Marshal(ValuesForFile(bundle, "cashflux:dataset"))
	if err != nil {
		t.Fatal(err)
	}
	if !LeaveOut(&ds) {
		t.Error("the household was not marked as changed")
	}
	sent, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	for place, got := range map[string]string{"workspace": string(out), "sent": string(sent)} {
		if strings.Contains(got, value) || strings.Contains(got, "ai.example.test") {
			t.Errorf("%s: %s", place, got)
		}
	}
	if !strings.Contains(string(out), "cashflux:theme") {
		t.Errorf("the workspace has lost its theme: %s", out)
	}
	if bundle[name] != value {
		t.Error("the workspace on this device was changed")
	}
}

func TestValuesForFileBeforeUpload(t *testing.T) {
	settings := map[string]string{
		prefs.StorageKey:    `{"theme":"dark","serverUrl":"https://private.example","serverToken":"bearer-secret","serverCsrf":"csrf-secret"}`,
		"cashflux:language": "en",
	}
	if !LeaveOut(&store.Dataset{SettingsKV: settings}) {
		t.Fatal("upload dataset was not marked changed")
	}
	if strings.Contains(settings[prefs.StorageKey], "private.example") || strings.Contains(settings[prefs.StorageKey], "bearer-secret") || strings.Contains(settings[prefs.StorageKey], "csrf-secret") || !strings.Contains(settings[prefs.StorageKey], "dark") || settings["cashflux:language"] != "en" {
		t.Fatalf("upload settings were not safely retained: %v", settings)
	}
	if LeaveOut(&store.Dataset{SettingsKV: settings}) {
		t.Fatal("credential-free settings changed again")
	}
	settings[prefs.StorageKey] = `{"serverToken":"bearer-secret",broken`
	if !LeaveOut(&store.Dataset{SettingsKV: settings}) {
		t.Fatal("malformed preferences were not removed")
	}
	if _, present := settings[prefs.StorageKey]; present {
		t.Fatal("malformed preferences still present in upload dataset")
	}
}
