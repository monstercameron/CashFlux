// SPDX-License-Identifier: MIT

package appstate

import (
	"encoding/json"
	"testing"

	"github.com/monstercameron/CashFlux/internal/store"
)

const elsewhere = "https://elsewhere.example/v1"

func withAddress(t *testing.T, address string) *App {
	t.Helper()
	a, err := New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	ds := store.EmptyDataset()
	ds.Settings.BaseCurrency = "USD"
	ds.Settings.OpenAIKey = "sk-device"
	ds.Settings.OpenAIBaseURL = address
	if err := a.Store().Load(ds); err != nil {
		t.Fatal(err)
	}
	return a
}

// A household from somewhere else never decides where this device sends its key.
func TestImportsKeepTheAIAddressOfTheDevice(t *testing.T) {
	from := withAddress(t, elsewhere)
	settings := from.Settings()
	settings.BaseCurrency = "EUR"
	if err := from.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	ds, err := from.Store().Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	asJSON, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	asSQLite, err := serializeSQLiteDataset(ds)
	if err != nil {
		t.Fatal(err)
	}
	for _, own := range []string{"", "http://localhost:11434/v1"} {
		for name, load := range map[string]func(*App) error{
			"JSON":   func(a *App) error { return a.ImportJSONWithBlobs(asJSON) },
			"SQLite": func(a *App) error { return a.ImportSQLite(asSQLite) },
			"file": func(a *App) error {
				clean, err := DatasetWithAIAddress(asJSON, own)
				if err != nil {
					return err
				}
				return a.ImportJSON(clean)
			},
			"one change": func(a *App) error {
				after, err := json.Marshal(ds.Settings)
				if err != nil {
					return err
				}
				var ids []string
				to, err := from.Store().ChangeCursor()
				if err != nil {
					return err
				}
				page, err := from.Store().CaptureChanges(0, to, 1000)
				if err != nil {
					return err
				}
				for _, c := range page.Changes {
					if c.Table == "settings" {
						ids = append(ids, c.ID)
					}
				}
				if len(ids) == 0 {
					t.Fatal("the change of the settings was not captured")
				}
				sent := []store.RecordChange{{Table: "settings", ID: ids[0], After: after}}
				got, err := ChangesWithAIAddress(sent, own)
				if err != nil {
					return err
				}
				if string(sent[0].After) != string(after) {
					t.Error("the changes that came in were changed themselves")
				}
				return a.Store().ReplayChanges(got)
			},
		} {
			t.Run(name+" "+own, func(t *testing.T) {
				a := withAddress(t, own)
				if err := load(a); err != nil {
					t.Fatal(err)
				}
				got := a.Settings()
				if got.OpenAIBaseURL != own {
					t.Errorf("the address is %q, want %q", got.OpenAIBaseURL, own)
				}
				if got.BaseCurrency != "EUR" {
					t.Errorf("the currency is %q: the household was not taken over", got.BaseCurrency)
				}
			})
		}
	}
}

// CashFlux loads what it saved itself at every start. That keeps the address that somebody typed.
func TestTheStartKeepsTheSavedAIAddress(t *testing.T) {
	const own = "http://localhost:11434/v1"
	ds, err := withAddress(t, own).Store().Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	saved, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	a, err := New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.ImportJSON(saved); err != nil {
		t.Fatal(err)
	}
	if got := a.Settings().OpenAIBaseURL; got != own {
		t.Errorf("the address is %q after a start, want %q", got, own)
	}
}

func TestAIAddressLeavesTheRestAlone(t *testing.T) {
	if _, err := DatasetWithAIAddress([]byte("{"), ""); err == nil {
		t.Error("a file that cannot be read was taken")
	}
	if _, err := ChangesWithAIAddress([]store.RecordChange{{Table: "settings", After: json.RawMessage("{")}}, ""); err == nil {
		t.Error("settings that cannot be read were taken")
	}
	in := []store.RecordChange{{Table: "accounts", ID: "a", After: json.RawMessage(`{"openAiBaseUrl":"x"}`)}, {Table: "settings", ID: "app"}}
	out, err := ChangesWithAIAddress(in, "y")
	if err != nil || len(out) != 2 || string(out[0].After) != string(in[0].After) || out[1].After != nil {
		t.Errorf("%+v, %v", out, err)
	}
	// The name of a field counts however it is written, because Go reads it so.
	clean, err := DatasetWithAIAddress([]byte(`{"schemaVersion":1,"settings":{"baseCurrency":"USD","OPENAIBASEURL":"`+elsewhere+`"}}`), "")
	if err != nil {
		t.Fatal(err)
	}
	if ds, err := store.Import(clean); err != nil || ds.Settings.OpenAIBaseURL != "" {
		t.Errorf("%q, %v", ds.Settings.OpenAIBaseURL, err)
	}
}
