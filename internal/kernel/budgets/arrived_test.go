// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Money that waits in an account whose currency has no rate is named and not added.
func TestWaitingSavingNamesARateThatIsMissing(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "yen", Name: "Yen", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "JPY", OwnerID: budgets.Shared, MonthlySavings: money.New(5000, "JPY")})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "in", AccountID: "yen", Date: date(time.March, 10), Amount: money.New(4000, "JPY")})
	got := page(t, budgets.New(f.Kernel), monthView(time.March, "")).Waiting
	if !got.Amount.IsZero() || len(got.Missing) != 1 || got.Missing[0] != "JPY" {
		t.Errorf("waiting is %+v, want the yen named", got)
	}
}
