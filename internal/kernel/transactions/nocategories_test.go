// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// A household without income categories has none to offer for money that came in, and still is not one
// without categories.
func TestNoCategories(t *testing.T) {
	f := kerneltest.New(t)
	api := transactions.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Accounts, account("checking", "Checking", domain.TypeChecking, "USD"))
	kerneltest.Seed(t, f, kernel.Transactions, spent("shop", "Corner Market", "", day(10), 20_00), spent("wage", "Employer", "", day(11), -500_00))
	none := func() []bool {
		return []bool{review(t, api, everything).NoCategories, filing(t, api, "shop", everything).NoCategories, filing(t, api, "wage", everything).NoCategories}
	}
	same(t, "without any", none(), []bool{true, true, true})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense})
	same(t, "with one for spending", none(), []bool{false, false, false})
	same(t, "offered for income", len(filing(t, api, "wage", everything).Categories), 0)
}
