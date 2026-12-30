// SPDX-License-Identifier: MIT

package unusable_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/unusable"
)

func found(t *testing.T, f *kerneltest.Fixture) []unusable.Thing {
	t.Helper()
	out, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]unusable.Thing, error) { return unusable.Of(r, f.Now()) })
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSavedValuesThatNobodyCanRead(t *testing.T) {
	for _, c := range []struct {
		table, name, text string
		word              unusable.Word // empty for one that is fine
	}{
		{"settingskv", "cashflux:prefs", `{"weekStart":"monday"`, unusable.Preferences},
		{"settingskv", "cashflux:prefs", `null`, unusable.Preferences},
		{"settingskv", "cashflux:prefs", `{"weekStart":"monday"}`, ""},
		{"settingskv", "cashflux:prefs", `{"payCycleAnchor":"soon"}`, unusable.Preferences},
		{"appkv", "cashflux:occurrences:paid", `[1]`, unusable.PaidBills},
		{"appkv", "cashflux:occurrences:paid", `{"recurring:gym|2026-03-01":1}`, ""},
		{"appkv", "cashflux:keep", `nonsense`, unusable.Keep},
		{"appkv", "cashflux:bills:smartconfig", `[]`, unusable.Keep},
		{"appkv", "cashflux:planning:config", `{"runwayBufferMinor":"much"}`, unusable.Keep},
		{"appkv", "cashflux:budgets:flex-months", `{`, unusable.Everyday},
		{"appkv", "cashflux:debt:config", `{"defaultExtraMinor":"a lot"}`, unusable.Debts},
		{"appkv", "cashflux:budgets:sweepconfig", `7`, unusable.Leftover},
		{"appkv", "cashflux:goals:roundupconfig", `[`, unusable.RoundUps},
		{"settingskv", "cashflux:taxes", `{`, unusable.Taxes},
		{"settingskv", "cashflux:retirement-plan", `[1]`, unusable.Retirement},
		{"appkv", "cashflux:reports", `{"ana":`, unusable.Reports},
		{"appkv", "cashflux:nav-menu:ana", `{`, unusable.Menu},
		{"settingskv", "cashflux:saved-txn-views", `{`, unusable.Views},
		{"appkv", "cashflux:txntemplates", `{`, unusable.Templates},
		{"appkv", "cashflux:invest:pools", `{`, unusable.Other},
		{"appkv", "cashflux:notify:feed", `{`, ""}, // the app makes that anew by itself
		{"settingskv", "cashflux:chat-system-prompt", `[Be brief`, ""},
		{"appkv", "cashflux:household:left:ana", `{Ana}`, ""},
		{"appkv", "cashflux:keep", ``, ""},
	} {
		f := kerneltest.New(t)
		f.Unreadable("the test is about it")
		f.Store.Write(t, c.table, c.name, c.text)
		want := []unusable.Thing(nil)
		if c.word != "" {
			want = []unusable.Thing{{Kind: unusable.Saved, ID: c.name, Name: string(c.word)}}
		}
		if got := found(t, f); !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %s: got %+v, want %+v", c.name, c.text, got, want)
		}
	}
}

// A rate that no currency has is named by its currency. The main currency needs none.
func TestRatesThatCannotBeRight(t *testing.T) {
	f := kerneltest.New(t)
	f.Store.Write(t, "settings", "app", json.RawMessage(`{"baseCurrency":"USD","fxRates":{"EUR":1e15,"JPY":0.0067,"USD":-1,"CHF":"soon"}}`))
	want := []unusable.Thing{{Kind: unusable.Rate, ID: "CHF", Name: "CHF"}, {Kind: unusable.Rate, ID: "EUR", Name: "EUR"}}
	if got := found(t, f); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// Whoever starts afresh has the usual choice, and the broken text is back with an Undo.
func TestRenew(t *testing.T) {
	f := kerneltest.New(t)
	f.Unreadable("the test is about it")
	f.Store.Write(t, "appkv", "cashflux:occurrences:paid", "{")
	f.Store.Write(t, "appkv", "cashflux:keep", `{"Amount":5,"Currency":"USD"}`)
	before := f.Store.Dump()
	renew := func(name string) (kernel.Receipt, error) {
		return f.Do(t.Context(), kernel.Command{Name: "test.renew", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error { return unusable.Renew(tx, name) }})
	}
	if _, err := renew("cashflux:keep"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a value that is fine was removed: %v", err)
	}
	receipt, err := renew("cashflux:occurrences:paid")
	if err != nil || len(found(t, f)) != 0 {
		t.Fatalf("still there: %+v, %v", found(t, f), err)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("the undo does not bring it back: %v", err)
	}
}
