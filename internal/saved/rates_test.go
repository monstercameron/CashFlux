// SPDX-License-Identifier: MIT

package saved_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

// longRates have more digits than a float64 holds.
var longRates = map[string]string{"EUR": "0.925925925925925925925926", "IRR": "0.000000006612345678"}

// unreadRate is what a later version or a damaged file may hold.
const unreadRate = `{"bid":0.61,"ask":0.62}`

// On no way that a household takes through the app may an exchange rate lose a digit, and one that
// can't be read must arrive as it is.
func TestExchangeRatesKeepTheirDigitsOnEveryWay(t *testing.T) {
	start := store.Dataset{Settings: store.Settings{
		BaseCurrency: "USD", FXRates: map[string]money.Rate{}, UnreadRates: map[string]json.RawMessage{"CAD": json.RawMessage(unreadRate)},
	}}
	for code, text := range longRates {
		rate, err := money.ParseRate(text)
		if err != nil {
			t.Fatal(err)
		}
		start.Settings.FXRates[code] = rate
	}
	for name, way := range map[string]func(t *testing.T, file []byte) []byte{
		"export and import": func(t *testing.T, file []byte) []byte { return exported(t, imported(t, file)) },
		"saved and opened": func(t *testing.T, file []byte) []byte {
			raw := saved.Checkpoint(exported(t, imported(t, file)), "g1")
			portable, err := saved.Portable(raw, nil)
			must(t, err)
			return []byte(portable)
		},
		"a journal on an older household": func(t *testing.T, file []byte) []byte {
			db := opened(t, store.Dataset{Settings: store.Settings{BaseCurrency: "USD"}})
			from, err := db.ChangeCursor()
			must(t, err)
			must(t, db.PutSettings(imported(t, file).Settings))
			_, changes, err := db.ChangesSince(from)
			must(t, err)
			if len(changes) != 1 {
				t.Fatalf("%d changes", len(changes))
			}
			raw, err := json.Marshal(changes) // as the journal and sync write them
			must(t, err)
			changes = nil
			must(t, json.Unmarshal(raw, &changes))
			portable, err := saved.Portable(string(exported(t, store.Dataset{Settings: store.Settings{BaseCurrency: "USD"}})), changes)
			must(t, err)
			return []byte(portable)
		},
		"undone in the history": func(t *testing.T, file []byte) []byte {
			db := opened(t, imported(t, file))
			from, err := db.ChangeCursor()
			must(t, err)
			must(t, db.PutSettings(store.Settings{BaseCurrency: "EUR"}))
			_, changes, err := db.ChangesSince(from)
			must(t, err)
			for i, c := range changes {
				changes[i].Before, changes[i].After = c.After, c.Before
			}
			must(t, db.ReplayChangesExpected(changes))
			ds, err := db.Snapshot()
			must(t, err)
			return exported(t, ds)
		},
		"only on the other device": func(t *testing.T, file []byte) []byte {
			return merged(t, exported(t, store.Dataset{Settings: store.Settings{BaseCurrency: "USD"}}), file)
		},
		"only on this device": func(t *testing.T, file []byte) []byte {
			return merged(t, file, exported(t, store.Dataset{Settings: store.Settings{BaseCurrency: "USD"}}))
		},
		"a backup of the device": func(t *testing.T, file []byte) []byte {
			raw, err := backup.MarshalEnvelope(backup.Envelope{Datasets: []string{string(file)}})
			must(t, err)
			all, err := backup.UnmarshalEnvelope(raw)
			must(t, err)
			return []byte(all.Datasets[0])
		},
		"the app": func(t *testing.T, file []byte) []byte {
			app := empty(t)
			must(t, app.ImportJSONWithBlobs(file))
			must(t, app.PutSettings(app.Settings()))
			out, err := app.ExportJSON()
			must(t, err)
			return out
		},
	} {
		t.Run(name, func(t *testing.T) { check(t, imported(t, way(t, exported(t, start))).Settings) })
	}
	t.Run("a database file", func(t *testing.T) {
		from, to := empty(t), empty(t)
		must(t, from.ImportJSON(exported(t, start)))
		file, err := from.ExportSQLite()
		must(t, err)
		must(t, to.ImportSQLite(file))
		check(t, to.Settings())
	})
}

// The sample household is written as it was while rates were float64: byte for byte, so a version from
// before reads it too. Changing one rate changes nothing else in the file.
func TestTheSampleIsWrittenAsBefore(t *testing.T) {
	compact := func(file []byte) string {
		var out bytes.Buffer
		must(t, json.Compact(&out, file))
		return out.String()
	}
	save := func(file []byte) []byte { // opens a file and saves it
		app := empty(t)
		must(t, app.ImportJSON(file))
		out, err := app.ExportJSON()
		must(t, err)
		return out
	}
	file := save(exported(t, store.SampleDataset())) // the first save brings the sample into the form of the app
	var before struct {
		Settings struct {
			FXRates map[string]float64 `json:"fxRates"`
		} `json:"settings"`
	}
	must(t, json.Unmarshal(file, &before))
	rates, err := json.Marshal(before.Settings.FXRates)
	must(t, err)
	if want := `{"CAD":0.74,"EUR":1.08,"GBP":1.27,"JPY":0.0066}`; string(rates) != want || !strings.Contains(compact(file), `"fxRates":`+want) {
		t.Errorf("the rates were written as %s, want %s", rates, want)
	}
	if again := save(file); !bytes.Equal(again, file) {
		t.Errorf("opening and saving changed the file: %s", differ(string(file), string(again)))
	}
	app := empty(t)
	must(t, app.ImportJSON(file))
	changed := app.Settings()
	changed.FXRates["EUR"], err = money.ParseRate("1.09")
	must(t, err)
	must(t, app.PutSettings(changed))
	again, err := app.ExportJSON()
	must(t, err)
	if want := strings.Replace(compact(file), `"EUR":1.08`, `"EUR":1.09`, 1); compact(again) != want {
		t.Errorf("changing one rate changed something else: %s", differ(want, compact(again)))
	}
}

// differ shows where two texts part.
func differ(want, got string) string {
	at := 0
	for at < min(len(want), len(got)) && want[at] == got[at] {
		at++
	}
	cut := func(s string) string { return s[max(0, at-80):min(len(s), at+80)] }
	return fmt.Sprintf("%q became %q", cut(want), cut(got))
}

// A backup has to come back in any case. A rate in it that can't be read stays as it was written, and
// its currency has no rate until somebody enters it again.
func TestABackupWithAnUnreadableRateComesBack(t *testing.T) {
	damaged := empty(t)
	must(t, damaged.ImportJSON([]byte(`{"schemaVersion":2,"settings":{"baseCurrency":"USD","fxRates":{"CHF":"one point one","EUR":"1.08"}}}`)))
	asJSON, err := damaged.ExportJSON()
	must(t, err)
	asDatabase, err := damaged.ExportSQLite()
	must(t, err)
	for name, restore := range map[string]func(*appstate.App) error{
		"JSON":     func(a *appstate.App) error { return a.ImportJSONWithBlobs(asJSON) },
		"database": func(a *appstate.App) error { return a.ImportSQLite(asDatabase) },
	} {
		app := empty(t)
		must(t, app.PutSettings(store.Settings{BaseCurrency: "EUR"}))
		must(t, restore(app))
		got := app.Settings()
		if got.BaseCurrency != "USD" || got.FXRates["EUR"].String() != "1.08" || got.UnreadRate("CHF") != "one point one" {
			t.Errorf("%s: came back as %+v", name, got)
		}
		if _, known := got.FXRates["CHF"]; known {
			t.Errorf("%s: CHF has a rate", name)
		}
		again, err := app.ExportJSON()
		must(t, err)
		if !bytes.Contains(again, []byte(`"one point one"`)) {
			t.Errorf("%s: the next backup lost what stood there", name)
		}
	}
}

func check(t *testing.T, got store.Settings) {
	t.Helper()
	for code, want := range longRates {
		if text := got.FXRates[code].String(); text != want {
			t.Errorf("%s is %s, want %s", code, text, want)
		}
	}
	var compact bytes.Buffer
	must(t, json.Compact(&compact, got.UnreadRates["CAD"]))
	if compact.String() != unreadRate {
		t.Errorf("the unreadable rate is %q now", compact.String())
	}
	if len(got.FXRates) != len(longRates) {
		t.Errorf("rates %v", got.FXRates)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func empty(t *testing.T) *appstate.App {
	t.Helper()
	app, err := appstate.New(&bytes.Buffer{}, false)
	must(t, err)
	return app
}

func imported(t *testing.T, file []byte) store.Dataset {
	t.Helper()
	ds, err := store.Import(file)
	must(t, err)
	return ds
}

func exported(t *testing.T, ds store.Dataset) []byte {
	t.Helper()
	file, err := store.Export(ds)
	must(t, err)
	return file
}

func opened(t *testing.T, ds store.Dataset) *store.SQLiteStore {
	t.Helper()
	db, err := store.NewMemory()
	must(t, err)
	t.Cleanup(func() { db.Close() })
	must(t, db.Load(ds))
	return db
}

func merged(t *testing.T, local, server []byte) []byte {
	t.Helper()
	out, _, err := syncengine.MergeDatasets(local, server, nil, nil, syncengine.PreferLocal)
	must(t, err)
	return out
}
