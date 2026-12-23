// SPDX-License-Identifier: MIT

package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// heldIn is a household with one account of 12,345 of the smallest units and a payment of 45 from it.
func heldIn(code string) Dataset {
	return Dataset{
		Accounts: []domain.Account{{ID: "a-" + code, Name: "Held", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: code, OpeningBalance: money.New(12345, code)}},
		Transactions: []domain.Transaction{{ID: "t-" + code, AccountID: "a-" + code, Desc: "Lunch",
			Date: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), Amount: money.New(-45, code)}},
		Settings: Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.1, "OMR": 2.6})},
	}
}

// asWritten is a household as the app of a version wrote it to a file.
func asWritten(t *testing.T, version int, ds Dataset) []byte {
	t.Helper()
	raw, err := Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	now := fmt.Sprintf(`"schemaVersion": %d,`, SchemaVersion)
	if !strings.Contains(string(raw), now) {
		t.Fatal("the file does not say its version")
	}
	return []byte(strings.Replace(string(raw), now, fmt.Sprintf(`"schemaVersion": %d,`, version), 1))
}

func openWith(t *testing.T, ds Dataset) *SQLiteStore {
	t.Helper()
	s, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := s.Load(ds); err != nil {
		t.Fatal(err)
	}
	return s
}

func readFile(t *testing.T, raw []byte) Dataset {
	t.Helper()
	ds, err := Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	return ds
}

func unitsIn(t *testing.T, s *SQLiteStore) currency.Units {
	t.Helper()
	settings, err := s.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	return settings.TwoDecimals
}

// asSQLite is the household as a database file of a version.
func asSQLite(t *testing.T, version int, ds Dataset) []byte {
	t.Helper()
	s := openWith(t, ds)
	if _, err := s.db.Exec("UPDATE settings SET data = json_remove(data, '$.twoDecimals')"); err != nil {
		t.Fatal(err)
	}
	raw, err := s.SerializeSQLite()
	if err != nil {
		t.Fatal(err)
	}
	if version != SchemaVersion {
		if raw[63] != SchemaVersion { // the last byte of user_version in the header of the file
			t.Fatal("the header of the database is not what it was")
		}
		raw[63] = byte(version)
	}
	return raw
}

func TestAmountsKeepTheirWorthInEveryCurrency(t *testing.T) {
	for _, code := range currency.OnceTwoDecimals() {
		own := currency.Units(nil)
		for _, tt := range []struct {
			name string
			read func() (Dataset, error)
			want currency.Units
		}{
			{"a file of version 1", func() (Dataset, error) { return Import(asWritten(t, 1, heldIn(code))) }, currency.Units{code}},
			{"a file of version 2", func() (Dataset, error) { return Import(asWritten(t, 2, heldIn(code))) }, currency.Units{code}},
			{"a file of this version", func() (Dataset, error) { return Import(asWritten(t, 3, heldIn(code))) }, own},
			{"a database of version 2", func() (Dataset, error) { return ImportSQLiteFile(asSQLite(t, 2, heldIn(code))) }, currency.Units{code}},
			{"a database of this version", func() (Dataset, error) { return ImportSQLiteFile(asSQLite(t, 3, heldIn(code))) }, own},
		} {
			ds, err := tt.read()
			if err != nil {
				t.Fatalf("%s, %s: %v", code, tt.name, err)
			}
			// Written, opened and saved again by this version, twice.
			for range 2 {
				s := openWith(t, ds)
				if ds, err = s.Snapshot(); err != nil {
					t.Fatal(err)
				}
				ds = readFile(t, asWritten(t, SchemaVersion, ds))
			}
			units, amount := ds.Settings.TwoDecimals, ds.Accounts[0].OpeningBalance
			if !slices.Equal(units, tt.want) || amount.Amount != 12345 {
				t.Errorf("%s, %s: %v in units %v, want 12345 in units %v", code, tt.name, amount, units, tt.want)
			}
			want := "123.45"
			if len(tt.want) == 0 {
				if want = "12345"; currency.Units(nil).Decimals(code) == 3 {
					want = "12.345"
				}
			}
			if got := units.Plain(amount); got != want {
				t.Errorf("%s, %s: shown as %s, want %s", code, tt.name, got, want)
			}
		}
	}
}

// Only what the household used stays: a currency that stands in the table of rates and nowhere else, as
// OMR here, gets its own decimals.
func TestACurrencyWithOnlyARateGetsItsOwnDecimals(t *testing.T) {
	if got := readFile(t, asWritten(t, 2, heldIn("KRW"))).Settings.TwoDecimals; !slices.Equal(got, currency.Units{"KRW"}) {
		t.Errorf("TwoDecimals = %v, want KRW only", got)
	}
}

func TestOnceTwoInFindsACurrencyWhereverItStands(t *testing.T) {
	for name, saved := range map[string]string{
		"an amount":                `{"limit":{"Amount":5,"Currency":"KRW"}}`,
		"a base currency":          `{"baseCurrency":"KRW"}`,
		"a name":                   `{"totals":{"KRW":5}}`,
		"small letters and spaces": `{"currency":" krw "}`,
		"a text inside a text":     `{"v":"{\"draft\":\"{\\\"code\\\":\\\"KRW\\\"}\"}"}`,
	} {
		if got := OnceTwoIn(json.RawMessage(saved)); !slices.Equal(got, currency.Units{"KRW"}) {
			t.Errorf("%s: %v, want KRW", name, got)
		}
	}
	for name, saved := range map[string]string{
		"a rate":                  `{"fxRates":{"KRW":"0.00075"},"fxUpdatedAt":{"KRW":"2026-01-01"}}`,
		"a change of the rates":   `[{"k":"fxRates","o":{"KRW":1},"n":{"KRW":2}}]`,
		"the list itself":         `{"twoDecimals":["KRW"]}`,
		"a word that contains it": `{"name":"KRW savings"}`,
		"others":                  `{"a":"USD","b":"JPY","c":"MGA","d":"XYZ"}`,
	} {
		if got := OnceTwoIn(json.RawMessage(saved)); len(got) != 0 {
			t.Errorf("%s: %v, want none", name, got)
		}
	}
}

// recordsOf are the changes by which a household gains what ds has.
func recordsOf(t *testing.T, ds Dataset) []RecordChange {
	t.Helper()
	raw := func(v any) json.RawMessage {
		out, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	var out []RecordChange
	for _, a := range ds.Accounts {
		out = append(out, RecordChange{Table: "accounts", ID: a.ID, After: raw(a)})
	}
	for _, x := range ds.Transactions {
		out = append(out, RecordChange{Table: "transactions", ID: x.ID, After: raw(x)})
	}
	return out
}

// The first records in a currency come in with the units that they were written with, and nothing that is
// already counted is read in another way.
func TestRecordsFromElsewhereKeepTheirWorth(t *testing.T) {
	old, now := currency.OnceTwoDecimals(), currency.Units(nil)
	uses := func(code string, units currency.Units) Dataset {
		ds := heldIn(code)
		ds.Settings.TwoDecimals = units
		return ds
	}
	for _, code := range []string{"KRW", "ISK", "KWD"} {
		two := currency.Units{code}
		for _, tt := range []struct {
			name    string
			here    Dataset
			from    currency.Units
			want    currency.Units
			refused bool
		}{
			{"the first ones, from an old app", uses("USD", nil), old, two, false},
			{"the first ones, from this app", uses("USD", nil), now, nil, false},
			{"in the old units, as here", uses(code, two), old, two, false},
			{"in their own, as here", uses(code, nil), now, nil, false},
			{"in the old units, unlike here", uses(code, nil), old, nil, true},
			{"in their own, unlike here", uses(code, two), now, two, true},
			{"in their own, where the last entry in the old units was removed", uses("USD", two), now, two, true},
		} {
			s := openWith(t, tt.here)
			before, err := s.Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			more := heldIn(code)
			more.Accounts[0].ID, more.Transactions[0].ID, more.Transactions[0].AccountID = "new", "new-t", "new"
			err = s.ReplayFrom(recordsOf(t, more), tt.from)
			after, readErr := s.Snapshot()
			if readErr != nil {
				t.Fatal(readErr)
			}
			if errors.Is(err, ErrOtherDecimals) != tt.refused || err != nil && !tt.refused {
				t.Errorf("%s, %s: %v, want refused: %v", code, tt.name, err, tt.refused)
			}
			if tt.refused && !reflect.DeepEqual(before, after) {
				t.Errorf("%s, %s: refused, and the household changed", code, tt.name)
			}
			if tt.refused && !strings.Contains(err.Error(), code) {
				t.Errorf("%s, %s: %q does not name the currency", code, tt.name, err)
			}
			if !slices.Equal(after.Settings.TwoDecimals, tt.want) {
				t.Errorf("%s, %s: units %v, want %v", code, tt.name, after.Settings.TwoDecimals, tt.want)
			}
		}
	}
}

// Whatever happens to the settings or to the entries, a currency is read as it was.
func TestTheUnitsOfAHouseholdStay(t *testing.T) {
	two := currency.Units{"KRW"}
	first := func(t *testing.T) (*SQLiteStore, []RecordChange) {
		s := openWith(t, heldIn("USD"))
		from, err := s.ChangeCursor()
		if err != nil {
			t.Fatal(err)
		}
		if err := s.ReplayFrom(recordsOf(t, heldIn("KRW")), currency.OnceTwoDecimals()); err != nil {
			t.Fatal(err)
		}
		through, err := s.ChangeCursor()
		if err != nil {
			t.Fatal(err)
		}
		page, err := s.CaptureChanges(from, through, 64)
		if err != nil {
			t.Fatal(err)
		}
		return s, page.Changes
	}
	for name, change := range map[string]func(*SQLiteStore, []RecordChange) error{
		"the first entry is undone": func(s *SQLiteStore, done []RecordChange) error {
			var back []RecordChange
			for _, c := range slices.Backward(done) {
				back = append(back, RecordChange{Table: c.Table, ID: c.ID, Before: c.After, After: c.Before})
			}
			return s.ReplayChanges(back)
		},
		"the last entry is removed": func(s *SQLiteStore, _ []RecordChange) error {
			_, first := s.DeleteTransaction("t-KRW")
			_, second := s.DeleteAccount("a-KRW")
			return errors.Join(first, second)
		},
		"everything is removed": func(s *SQLiteStore, _ []RecordChange) error { return s.Wipe() },
		"a form saves settings that it read before": func(s *SQLiteStore, _ []RecordChange) error {
			return s.PutSettings(Settings{BaseCurrency: "EUR"})
		},
		"an older device changes the settings": func(s *SQLiteStore, _ []RecordChange) error {
			return s.ReplayFrom([]RecordChange{{Table: "settings", ID: "app", After: json.RawMessage(`{"baseCurrency":"EUR"}`)}}, currency.OnceTwoDecimals())
		},
		"another device removes the settings": func(s *SQLiteStore, _ []RecordChange) error {
			return s.ReplayFrom([]RecordChange{{Table: "settings", ID: "app"}}, nil)
		},
	} {
		s, done := first(t)
		if err := change(s, done); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := unitsIn(t, s); !slices.Equal(got, two) {
			t.Errorf("%s: units %v, want %v", name, got, two)
		}
	}
}

// Another whole household brings its own units, and those of the one before are forgotten.
func TestAnotherHouseholdBringsItsUnits(t *testing.T) {
	s := openWith(t, readFile(t, asWritten(t, 2, heldIn("KRW"))))
	if err := s.Load(readFile(t, asWritten(t, 2, heldIn("KWD")))); err != nil {
		t.Fatal(err)
	}
	if got := unitsIn(t, s); !slices.Equal(got, currency.Units{"KWD"}) {
		t.Errorf("units %v, want KWD", got)
	}
	from, err := s.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	now, _, err := s.GetRecord(t.Context(), "settings", "app")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.TurnAt(t.Context(), from, []RecordChange{{Table: "settings", ID: "app", Before: now.Data, After: json.RawMessage(`{"baseCurrency":"USD"}`)}}); err != nil {
		t.Fatal(err)
	}
	if got := unitsIn(t, s); len(got) != 0 {
		t.Errorf("units %v after the household became one without, want none", got)
	}
}

func TestJoinUnits(t *testing.T) {
	with := func(code string, units ...string) Dataset {
		ds := heldIn(code)
		ds.Settings.TwoDecimals = units
		return ds
	}
	for _, tt := range []struct {
		name string
		a, b Dataset
		want currency.Units
		err  error
	}{
		{"one used it before, the other never", with("KRW", "KRW"), with("USD"), currency.Units{"KRW"}, nil},
		{"each another one", with("KRW", "KRW"), with("KWD", "KWD"), currency.Units{"KRW", "KWD"}, nil},
		{"both the same", with("KRW", "KRW"), with("KRW", "KRW"), currency.Units{"KRW"}, nil},
		{"both with its own", with("KRW"), with("KRW"), nil, nil},
		{"counted in two ways", with("KRW", "KRW"), with("KRW"), nil, ErrOtherDecimals},
	} {
		for _, pair := range [][2]Dataset{{tt.a, tt.b}, {tt.b, tt.a}} {
			got, err := JoinUnits(pair[0], pair[1])
			if !errors.Is(err, tt.err) || !slices.Equal(got, tt.want) {
				t.Errorf("%s: %v, %v, want %v, %v", tt.name, got, err, tt.want, tt.err)
			}
		}
	}
}

func TestFollowUnits(t *testing.T) {
	s := openWith(t, heldIn("USD"))
	var told []currency.Units
	s.FollowUnits(func(u currency.Units) { told = append(told, u) })
	expect := func(what string, want ...currency.Units) {
		t.Helper()
		if !slices.EqualFunc(told, want, func(a, b currency.Units) bool { return slices.Equal(a, b) }) {
			t.Errorf("%s: told %v, want %v", what, told, want)
		}
		told = nil
	}
	expect("at once", nil)
	if _, err := s.DeleteTransaction("t-USD"); err != nil {
		t.Fatal(err)
	}
	expect("a payment is no reason")
	if err := s.ReplayFrom(recordsOf(t, heldIn("KRW")), currency.OnceTwoDecimals()); err != nil {
		t.Fatal(err)
	}
	expect("the first entry of an old app", currency.Units{"KRW"})
	other := openWith(t, heldIn("USD"))
	if err := other.Load(readFile(t, asWritten(t, 2, heldIn("KWD")))); err != nil {
		t.Fatal(err)
	}
	expect("a second household that is only read")
	if err := s.Load(readFile(t, asWritten(t, 2, heldIn("KWD")))); err != nil {
		t.Fatal(err)
	}
	expect("another household opens", currency.Units{"KWD"})
}

// Undoing an ordinary settings change is refused in clear words after another device has added a
// currency to twoDecimals in between, leaving both twoDecimals and the saved settings intact.
func TestUndoOrdinarySettingsChangeRefusedAfterTwoDecimalsAdded(t *testing.T) {
	s := openWith(t, heldIn("USD"))
	from, err := s.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PutSettings(Settings{BaseCurrency: "EUR"}); err != nil {
		t.Fatal(err)
	}
	through, err := s.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	page, err := s.CaptureChanges(from, through, 64)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ReplayFrom(recordsOf(t, heldIn("KRW")), currency.OnceTwoDecimals()); err != nil {
		t.Fatal(err)
	}
	var undo []RecordChange
	for _, c := range slices.Backward(page.Changes) {
		undo = append(undo, RecordChange{Table: c.Table, ID: c.ID, Before: c.After, After: c.Before})
	}
	err = s.ReplayChangesExpected(undo)
	if err == nil || !strings.Contains(err.Error(), "changed since this undo point; it was not overwritten") {
		t.Fatalf("ReplayChangesExpected err = %v, want clear refusal", err)
	}
	if got := unitsIn(t, s); !slices.Equal(got, currency.Units{"KRW"}) {
		t.Errorf("units after refused undo = %v, want KRW", got)
	}
	snap, err := s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if snap.Settings.BaseCurrency != "EUR" {
		t.Errorf("baseCurrency after refused undo = %q, want EUR", snap.Settings.BaseCurrency)
	}
}
