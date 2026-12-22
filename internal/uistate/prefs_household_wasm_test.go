// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"encoding/json"
	"testing"

	"github.com/monstercameron/CashFlux/internal/prefs"
)

// The preferences that were read a moment ago are those of the household that was open then. When
// another one is loaded in the meantime, its own count at once.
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
