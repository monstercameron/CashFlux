// SPDX-License-Identifier: MIT

package categories_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// A fee inside a retirement account cannot be deducted. The category says the same as the taxes on Reports,
// and so does what an edit changes.
func TestDeductibleSpendingLeavesRetirementAccountsOut(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "pension", Name: "Pension", Currency: "USD", Type: domain.TypeRetirement})
	fee := row("fee", day(2026, time.March, 2), "meals", -700)
	fee.AccountID = "pension"
	kerneltest.Seed(t, f, kernel.Transactions, fee)
	if sum := details(t, api, "meals").Tax.Sum; sum.Amount.Amount != 5000 {
		t.Errorf("deductible: %+v, want $50.00", sum)
	}
	d := must[categories.Form](t)(api.Form(t.Context(), "meals", "")).Draft
	d.Deductible = false
	if got := must[categories.EditEffects](t)(api.TryEdit(t.Context(), d)); got.Tax.Drops == nil || got.Tax.Drops.Amount != 5000 {
		t.Errorf("without the mark: %+v, want $50.00 less", got.Tax)
	}
}

// A merge that changes only spending in francs, for which there is no exchange rate, used to say nothing at all
// about the taxes.
func TestAChangeOfTheTaxesNamesTheCurrencyWithoutARate(t *testing.T) {
	f, api := household(t)
	hotel := row("hotel", day(2026, time.March, 2), "abroad", -700)
	hotel.Amount.Currency, hotel.AccountID = "CHF", "francs"
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "francs", Name: "Francs", Currency: "CHF", Type: domain.TypeChecking})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "abroad", Name: "Abroad", Kind: domain.KindExpense, Deductible: true})
	kerneltest.Seed(t, f, kernel.Transactions, hotel)
	d := must[categories.Form](t)(api.Form(t.Context(), "abroad", "")).Draft
	d.Deductible = false
	got := must[categories.EditEffects](t)(api.TryEdit(t.Context(), d)).Tax
	if got.Adds != nil || got.Drops != nil || !slices.Equal(got.Missing, []string{"CHF"}) {
		t.Errorf("without the mark: %+v, want only that francs have no rate", got)
	}
}
