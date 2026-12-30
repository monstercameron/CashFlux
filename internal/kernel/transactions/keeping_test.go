// SPDX-License-Identifier: MIT

package transactions_test

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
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
	_, err := reverse(t, f, out)
	if got := refusal(t, err); got.Code != transactions.RuleGroup || len(got.Args) != 2 || got.Args[0] != "Coats" {
		t.Errorf("got %+v, want the payment that would be in both", got)
	}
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
	refused(t, transactions.RuleMoneyBack)(reverse(t, f, moved))
}

// refusal returns the problem of a refusal.
func refusal(t *testing.T, err error) kernel.Problem {
	t.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("got %v, want a refusal", err)
	}
	return invalid.Problems[0]
}

// Money back that is in a category for income already stops no Undo that has nothing to do with it, and a refusal
// says which payment it is about.
func TestOldMoneyBackUnderIncomeStopsNothingElse(t *testing.T) {
	f, _ := household(t)
	put := func(plan func(tx *kernel.Tx) error) kernel.Receipt {
		return done(t)(f.Do(t.Context(), kernel.Command{Name: "test.put", Needs: kernel.EditRecords, Plan: plan}))
	}
	category := func(id, name string, kind domain.CategoryKind) func(tx *kernel.Tx) error {
		return func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Categories, domain.Category{ID: id, Name: name, Kind: kind})
		}
	}
	put(category("wages", "Wages", domain.KindIncome))
	put(category("gifts", "Gifts", domain.KindIncome))
	turned := put(category("gifts", "Gifts", domain.KindExpense))
	back := func(id, category string) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "checking", Payee: "Shop " + id, CategoryID: category, Amount: usd(20_00), Date: kerneltest.Now, MoneyBack: true}
	}
	f.Broken("money back in a category for income, from an earlier version", integrity.CheckMoneyBackCategory)
	kerneltest.Seed(t, f, kernel.Transactions, back("old", "wages"))
	again := done(t)(f.Undo(t.Context(), turned))
	done(t)(f.Undo(t.Context(), again))
	put(func(tx *kernel.Tx) error { return kernel.Put(tx, kernel.Transactions, back("new", "gifts")) })
	_, err := reverse(t, f, turned)
	if got := refusal(t, err); got.Code != transactions.RuleMoneyBack || got.Args[0] != "Shop new" || got.Args[2] != "Gifts" {
		t.Errorf("got %+v, want the new one in Gifts", got)
	}
}
