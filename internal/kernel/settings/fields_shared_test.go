// SPDX-License-Identifier: MIT

package settings_test

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
)

// An earlier version let two fields of one record have the same name for formulas, so a value written
// for one also showed in the other (#635). Mending or deleting one must not take the value of the other.
func TestTwoFieldsWithOneKeyAreTakenApart(t *testing.T) {
	miles := func(id, name string) customfields.Def {
		return customfields.Def{ID: id, EntityType: "transaction", Key: "miles", Label: name, Type: customfields.TypeNumber}
	}
	for name, test := range map[string]struct {
		do   func(t *testing.T, api settings.API) error
		want map[string]any
	}{
		"another key": {func(t *testing.T, api settings.API) error {
			field := fieldOf(t, api, "b")
			edit := settings.FieldEdit{FieldDraft: field.FieldDraft, Stamp: field.Stamp}
			edit.Key = "way"
			_, err := api.EditField(t.Context(), edit)
			return err
		}, map[string]any{"miles": 7.0, "way": 7.0}},
		"deleted": {func(t *testing.T, api settings.API) error {
			_, err := api.RemoveField(t.Context(), "b")
			return err
		}, map[string]any{"miles": 7.0}},
	} {
		for _, formula := range []string{"", "2*cf_txn_miles"} {
			t.Run(name+" "+formula, func(t *testing.T) {
				f, api, _ := household(t)
				kerneltest.Seed(t, f, kernel.CustomFields, miles("a", "Miles"), miles("b", "Way"))
				kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "t", AccountID: "dollars", Date: today, Amount: money.New(-1, "USD"), Custom: map[string]any{"miles": 7}})
				if formula != "" {
					kerneltest.Seed(t, f, kernel.Formulas, domain.Formula{ID: "x", Name: "x", Expr: formula})
				}
				if err := test.do(t, api); err != nil {
					t.Fatalf("the formula still has the other field: %v", err)
				}
				if got := kerneltest.All(t, f, kernel.Transactions)[0].Custom; !reflect.DeepEqual(got, test.want) {
					t.Errorf("got %v, want %v", got, test.want)
				}
			})
		}
	}
}
