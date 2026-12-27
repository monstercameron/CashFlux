// SPDX-License-Identifier: MIT

package categories_test

import (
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
	if got := must[categories.EditEffects](t)(api.TryEdit(t.Context(), d)); got.Tax.Drops == nil || got.Tax.Drops.Amount.Amount != 5000 {
		t.Errorf("without the mark: %+v, want $50.00 less", got.Tax)
	}
}
