// SPDX-License-Identifier: MIT

package transactions_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

func TestFormOffersEntryOwnArchivedAccount(t *testing.T) {
	f, api := household(t)
	x := spent("arch", "Shop", "fun", day(9), 5_00)
	x.AccountID = "old"
	kerneltest.Seed(t, f, kernel.Transactions, x)
	has := func(all []transactions.AccountChoice) bool {
		return slices.ContainsFunc(all, func(a transactions.AccountChoice) bool { return a.ID == "old" })
	}
	if !has(form(t, api, "arch").Accounts) {
		t.Error("the entry's own archived account is not among the choices")
	}
	if has(form(t, api, "mystery").Accounts) || has(form(t, api, "").Accounts) {
		t.Error("an archived account is offered to another entry")
	}
}
