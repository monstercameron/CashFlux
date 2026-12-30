// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
)

// TestSavingOverIncomeNamesBudgetsToo pins budgets-1 garbage G1: when budgets plus saving exceed
// income, "Saving each month" must not claim the saving alone is more than the income.
func TestSavingOverIncomeNamesBudgetsToo(t *testing.T) {
	app, api := household(t)
	// Income $2,000, budgets $1,800, saving $300 -> $100 over income together.
	if _, err := api.SetIncome(t.Context(), budgets.Income{Kind: budgets.FixedIncome, Fixed: usd(200000)}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetMonthlySavings(t.Context(), "savings", usd(30000)); err != nil {
		t.Fatal(err)
	}
	s := open(t, app, api, "/budgets?open=saving")
	s.WaitFor("over-income wording includes budgets", has(s, "With your budgets, that is $100 more than your income."))
	if strings.Contains(s.Text(), "That is $100 more than your income.") {
		t.Errorf("misleading wording remained: %s", s.Text())
	}
}
