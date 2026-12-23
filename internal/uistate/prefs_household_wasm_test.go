// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"encoding/json"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

// The preferences that were read a moment ago belong to the household that was
// open then. When another household is loaded or imported within the cache
// window (such as right after unlocking or switching), its own preferences must
// be returned immediately instead of the previous household's cached defaults.
func TestPreferencesAreThoseOfTheOpenHousehold(t *testing.T) {
	open := txFilterInitialApp(t)
	own := prefs.Default()
	own.BudgetIncomeMode, own.MonthlyIncomeMinor = "fixed", 6000_00
	text, err := json.Marshal(own)
	if err != nil {
		t.Fatal(err)
	}
	if err := open.SetSettingKV(prefsStoreID, string(text)); err != nil {
		t.Fatal(err)
	}
	file, err := open.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}

	loaded := txFilterInitialApp(t) // another household, and an empty one
	if got := LoadPrefs(); got.MonthlyIncomeMinor != 0 {
		t.Fatalf("an empty household has the income of the one before: %d", got.MonthlyIncomeMinor)
	}
	if err := loaded.ImportJSON(file); err != nil {
		t.Fatal(err)
	}
	if got := LoadPrefs(); got.BudgetIncomeMode != "fixed" || got.MonthlyIncomeMinor != 6000_00 {
		t.Fatalf("income after loading = %q, %d", got.BudgetIncomeMode, got.MonthlyIncomeMinor)
	}
}

func TestPreferencesBeforeAppInitAreNotCachedAcrossUnlock(t *testing.T) {
	prev := appstate.Default
	t.Cleanup(func() {
		appstate.Default = prev
		invalidatePrefsCache()
	})

	appstate.Default = nil
	invalidatePrefsCache()
	if got := LoadPrefs(); got.MonthlyIncomeMinor != 0 {
		t.Fatalf("pre-init LoadPrefs = %d, want 0", got.MonthlyIncomeMinor)
	}

	loaded := txFilterInitialApp(t)
	own := prefs.Default()
	own.BudgetIncomeMode, own.MonthlyIncomeMinor = "fixed", 6000_00
	text, err := json.Marshal(own)
	if err != nil {
		t.Fatal(err)
	}
	if err := loaded.SetSettingKV(prefsStoreID, string(text)); err != nil {
		t.Fatal(err)
	}
	if got := LoadPrefs(); got.BudgetIncomeMode != "fixed" || got.MonthlyIncomeMinor != 6000_00 {
		t.Fatalf("post-init LoadPrefs = %q, %d", got.BudgetIncomeMode, got.MonthlyIncomeMinor)
	}
}
