// SPDX-License-Identifier: MIT

package device_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/store"
)

// How a device uses a server is its own affair: a backup, a copy and a new workspace leave it as it is,
// while the look comes from the file.
func TestHowTheDeviceUsesAServerStays(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	set := func(raw string) { t.Helper(); ok(t, f.app.SetSettingKV("cashflux:prefs", raw)) }
	check := func(when, accent string) {
		t.Helper()
		raw, _ := f.app.GetSettingKV("cashflux:prefs")
		var got map[string]any
		ok(t, json.Unmarshal([]byte(raw), &got))
		if got["serverMode"] != "self-hosted" || got["connectionSegment"] != "server" || got["backendDisabled"] != nil || got["serverUrl"] != "https://home.example" {
			t.Errorf("%s the device uses its server like this: %s", when, raw)
		}
		if accent != "" && got["accent"] != accent {
			t.Errorf("%s the accent is %v, want %s", when, got["accent"], accent)
		}
	}
	set(`{"accent":"#111111","serverMode":"local","connectionSegment":"off","backendDisabled":true,"serverUrl":"https://old.example"}`)
	file := must(t, with(f.Backup, ""))

	set(`{"accent":"#222222","serverMode":"self-hosted","connectionSegment":"server","serverUrl":"https://home.example"}`)
	in := f.read(t, file.Data, "")
	if in.Kind != settings.IncomingBackup {
		t.Fatalf("read %+v", in)
	}
	kept := must(t, with(f.Accept, in.ID))
	check("after a backup", "#111111")
	must(t, with(f.GoBack, kept.ID))
	check("after going back", "#222222")
	ok(t, f.AddBook(ctx, "boat", "Boat"))
	check("in a new workspace", "")
}

// A backup can come from another device and hold what belongs to that one, as those of earlier versions do.
// Nothing of it gets here, neither to a device without a server nor to one with its own.
func TestABackupBringsNothingOfAnotherDevice(t *testing.T) {
	const connected = `{"accent":"#111111","serverMode":"self-hosted","connectionSegment":"server","serverUrl":"https://theirs.example","serverToken":"theirs-token","serverCsrf":"theirs-csrf"}`
	theirs := map[string]string{
		"cashflux:prefs": connected, "cashflux:credvault": "theirs-vault", "cashflux:applock": "theirs-lock", "cashflux:member-pins": "theirs-pins",
		"cashflux:cred:openai": "theirs-cred", "cashflux:webauthn-id": "theirs-passkey", "cashflux:websearch-key": "theirs-search",
	}
	for own, server := range map[string]bool{
		`{"accent":"#222222"}`: false,
		`{"accent":"#222222","serverMode":"self-hosted","serverUrl":"https://home.example","serverToken":"home-token"}`: true,
	} {
		f := home(t)
		ok(t, f.app.SetSettingKV("cashflux:prefs", own))
		file := backup.Envelope{
			WorkspaceRegistry: `{"workspaces":[{"id":"default","name":"Household"},{"id":"shop","name":"Shop"}],"activeId":"default"}`,
			Appearance:        backup.Appearance{Prefs: connected},
		}
		for _, id := range []string{"a", "b"} {
			raw, err := json.Marshal(map[string]any{
				"schemaVersion": store.SchemaVersion, "accounts": []any{account(id)}, "appState": theirs, "settingsState": theirs,
				"settings": map[string]string{"baseCurrency": "USD", "openAiKey": "theirs-openai", "openAiBaseUrl": "https://theirs.example/v1"},
			})
			ok(t, err)
			file.Datasets = append(file.Datasets, string(raw))
		}
		data, err := backup.MarshalEnvelope(file)
		ok(t, err)
		must(t, with(f.Accept, f.read(t, data, "").ID))
		check := func(accounts string) {
			t.Helper()
			raw, err := f.app.ExportJSON()
			ok(t, err)
			for name, value := range f.drawer.values {
				raw = append(raw, name+"="+value...)
			}
			if got := string(raw); f.accounts() != accounts || strings.Contains(got, "theirs") || strings.Contains(got, "home.example") != server {
				t.Errorf("with the preferences %s: %s is open, something of the other device is here: %v, the own server: %v", own, f.accounts(), strings.Contains(got, "theirs"), strings.Contains(got, "home.example"))
			}
			if saved, _ := f.app.GetSettingKV("cashflux:prefs"); !server && strings.Contains(saved, "server") {
				t.Errorf("a device without a server uses one: %s", saved)
			}
		}
		check("a")
		ok(t, f.OpenBook(t.Context(), "shop"))
		check("b")
	}
}
