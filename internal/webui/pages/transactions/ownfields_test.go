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

// The household's own fields read like everything else in a drawer, and an empty one is not named.
func TestTheOwnFieldsOfATransaction(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.CustomFields,
		customfields.Def{ID: "a", EntityType: "transaction", Key: "until", Label: "Warranty until", Type: customfields.TypeDate},
		customfields.Def{ID: "b", EntityType: "transaction", Key: "meter", Label: "Meter", Type: customfields.TypeNumber},
		customfields.Def{ID: "c", EntityType: "transaction", Key: "shelf", Label: "Shelf", Type: customfields.TypeText})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{ID: "drill", AccountID: "checking", Date: march(10), Payee: "Tool Shop", Desc: "Tool Shop", Amount: usd(-90_00),
		Custom: map[string]any{"until": "2029-01-05", "meter": 20000000.0, "shelf": ""}})
	s := real(t, app, "/transactions?open=drill")
	s.WaitFor("the fields", has(s, "Warranty until", "Jan 5, 2029", "Meter", "20000000"))
	if has(s, "Shelf")() {
		t.Error("a field that holds nothing is named")
	}
}
