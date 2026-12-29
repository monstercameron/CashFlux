// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// TestOwnFieldKeepsAChoiceThatIsGone checks that an entry whose own field holds a removed choice
// or an older value type can still be edited elsewhere without losing that value, while a required
// empty field is still refused.
func TestOwnFieldKeepsAChoiceThatIsGone(t *testing.T) {
	for _, c := range []struct {
		name    string
		value   any
		typ     customfields.FieldType
		req     bool
		opt     []string
		wantErr bool
	}{
		{"choice is gone", "Rome", customfields.TypeSelect, false, []string{"Paris"}, false},
		{"text became number", "Rome", customfields.TypeNumber, false, nil, false},
		{"text became date", "Rome", customfields.TypeDate, false, nil, false},
		{"text became yes/no", "Rome", customfields.TypeBool, false, nil, false},
		{"number became text", 5.5, customfields.TypeText, false, nil, false},
		{"a list", []any{"x", map[string]any{"y": 1.0}}, customfields.TypeText, false, nil, false},
		{"now required, empty", nil, customfields.TypeText, true, nil, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, api := household(t)
			x := spent("x", "Market", "food", day(3), 50_00)
			if c.value != nil {
				x.Custom = map[string]any{"trip": c.value, "gone": "kept"}
			}
			kerneltest.Seed(t, f, kernel.Transactions, x)
			kerneltest.Seed(t, f, kernel.CustomFields, customfields.Def{
				ID: "f", EntityType: "transaction", Key: "trip", Label: "Trip", Type: c.typ, Options: c.opt, Required: c.req,
			})
			form, err := api.Form(t.Context(), "x", transactions.Seed{})
			if err != nil {
				t.Fatal(err)
			}
			form.Edit.Note = "n"
			_, err = api.Edit(t.Context(), form.Edit)
			if (err != nil) != c.wantErr {
				t.Fatalf("Edit err = %v, wantErr %v", err, c.wantErr)
			}
			if !c.wantErr {
				if got := record(t, f, kernel.Transactions, "x"); got.Note != "n" {
					t.Fatalf("note = %q, want n", got.Note)
				}
			}
		})
	}
}
