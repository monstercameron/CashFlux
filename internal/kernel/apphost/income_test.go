// SPDX-License-Identifier: MIT

package apphost

import (
	"io"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestTheCurrencyIsFreeWithoutATypedIncome fails when a household that took its only amount out again
// still cannot choose its currency (#739).
func TestTheCurrencyIsFreeWithoutATypedIncome(t *testing.T) {
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(app, Options{})
	if err != nil {
		t.Fatal(err)
	}
	fixed := func() bool {
		t.Helper()
		page, err := h.Setup.Page(t.Context(), setup.View{})
		if err != nil {
			t.Fatal(err)
		}
		return page.CurrencyFixed
	}
	if fixed() {
		t.Fatal("an empty household has an amount")
	}
	if _, err := h.Budgets.SetIncome(t.Context(), budgets.Income{Kind: budgets.FixedIncome, Fixed: money.New(400000, "USD")}); err != nil {
		t.Fatal(err)
	}
	if !fixed() {
		t.Error("the income would become an amount in another currency")
	}
	if _, err := h.Budgets.RemoveIncome(t.Context()); err != nil {
		t.Fatal(err)
	}
	if fixed() {
		t.Error("nothing is left, and the currency is fixed")
	}
}
