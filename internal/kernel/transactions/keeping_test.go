// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

func reverse(t *testing.T, f *kerneltest.Fixture, r kernel.Receipt) (kernel.Receipt, error) {
	t.Helper()
	return f.Reverse(t.Context(), r.EntryID, func(*kernel.Tx, kernel.Reversal) error { return nil })
}

// A coat was one of the payments of a purchase, was taken out, and is part of another purchase now.
func TestAnUndoLeavesAPaymentInOnePurchase(t *testing.T) {
	f, api := linkable(t)
	done(t)(api.Group(t.Context(), "first", refs(t, api, "coat", "gym-paid")))
	out := done(t)(api.Unlink(t.Context(), transactions.Link{Transaction: refs(t, api, "coat")[0], Kind: transactions.LinkOrder, RecordID: "first"}))
	second := done(t)(api.Group(t.Context(), "second", refs(t, api, "coat", "shoes")))
	refused(t, transactions.RuleGroup)(reverse(t, f, out))
	done(t)(reverse(t, f, second))
	done(t)(reverse(t, f, out))
}

// A category that money back was taken out of became one for income since.
func TestAnUndoPutsNoMoneyBackUnderIncome(t *testing.T) {
	f, _ := household(t)
	back := domain.Transaction{ID: "back", AccountID: "checking", Payee: "Shop", CategoryID: "gifts", Amount: usd(20_00), Date: kerneltest.Now, MoneyBack: true}
	put := func(plan func(tx *kernel.Tx) error) kernel.Receipt {
		return done(t)(f.Do(t.Context(), kernel.Command{Name: "test.put", Needs: kernel.EditRecords, Plan: plan}))
	}
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "gifts", Name: "Gifts", Kind: domain.KindExpense})
	put(func(tx *kernel.Tx) error { return kernel.Put(tx, kernel.Transactions, back) })
	back.CategoryID = "food"
	moved := put(func(tx *kernel.Tx) error { return kernel.Put(tx, kernel.Transactions, back) })
	put(func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Categories, domain.Category{ID: "gifts", Name: "Gifts", Kind: domain.KindIncome})
	})
	refused(t, transactions.ProblemMoneyBackIncome)(reverse(t, f, moved))
}
