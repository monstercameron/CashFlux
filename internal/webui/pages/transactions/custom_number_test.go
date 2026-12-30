// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestEditTransactionKeepsUntouchedLegacyCustomFieldValues(t *testing.T) {
	for name, c := range map[string]struct {
		def customfields.Def
		val any
	}{
		"choice": {customfields.Def{Type: customfields.TypeSelect, Options: []string{"Paris"}}, "Rome"},
		"number": {customfields.Def{Type: customfields.TypeNumber}, "Rome"},
		"date":   {customfields.Def{Type: customfields.TypeDate}, "Rome"},
		"yesno":  {customfields.Def{Type: customfields.TypeBool}, "Rome"},
		"reqyes": {customfields.Def{Type: customfields.TypeBool, Required: true}, "Rome"},
		"reqsel": {customfields.Def{Type: customfields.TypeSelect, Options: []string{"Paris"}, Required: true}, "Rome"},
		"text":   {customfields.Def{Type: customfields.TypeText}, 5.5},
	} {
		t.Run(name, func(t *testing.T) {
			app := household(t)
			d := c.def
			d.ID, d.EntityType, d.Key, d.Label = "f", "transaction", "trip", "Trip"
			kerneltest.Seed(t, app.Fixture, kernel.CustomFields, d)
			kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{
				ID: "x", AccountID: "checking", Date: march(9), Payee: "Old Shop", Desc: "Old Shop",
				Amount: usd(-5_00), CategoryID: "food", Reviewed: true, Custom: map[string]any{"trip": c.val},
			})
			s := real(t, app, "/transactions?edit=x")
			waitDialogForm(s)
			s.Fill("Amount", "6.00")
			press(t, s, "Save changes")
			s.Rest()
			got := stored(t, app, "x")
			if got.Amount != usd(-6_00) || got.Custom["trip"] != c.val {
				t.Errorf("amount %v, trip %v; drawer: %.900s", got.Amount, got.Custom["trip"], dialogText(s))
			}
		})
	}
}

func TestCustomNumberFieldStillRejectsTypedLetters(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.CustomFields, customfields.Def{
		ID: "f", EntityType: "transaction", Key: "trip", Label: "Trip", Type: customfields.TypeNumber,
	})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{
		ID: "x", AccountID: "checking", Date: march(9), Payee: "Old Shop", Desc: "Old Shop",
		Amount: usd(-5_00), CategoryID: "food", Reviewed: true, Custom: map[string]any{"trip": "Rome"},
	})
	s := real(t, app, "/transactions?edit=x")
	waitDialogForm(s)
	s.Fill("Trip", "abc")
	press(t, s, "Save changes")
	s.WaitFor("number error", has(s, "Enter a number."))
	if got := stored(t, app, "x"); got.Custom["trip"] != "Rome" {
		t.Errorf("rejected edit changed trip to %v", got.Custom["trip"])
	}

	// Replacing the legacy text with a real number saves the new number.
	s.Fill("Trip", "42")
	press(t, s, "Save changes")
	s.WaitFor("saved", func() bool { return stored(t, app, "x").Custom["trip"] == float64(42) })
}
