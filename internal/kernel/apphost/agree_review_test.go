// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
)

// The number on Home leads to Review, so Review has to list that many: also what is dated after today, what
// is in a category that is gone, and a transfer without its other side.
func TestHomeCountsWhatReviewLists(t *testing.T) {
	f := kerneltest.New(t)
	f.Broken("half a transfer waits in Review", integrity.CheckTransferOrphan)
	today := f.Kernel.Today()
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(0, "USD")},
		domain.Account{ID: "savings", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: money.New(0, "USD")})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	row := func(id string, days int, amount int64, change func(*domain.Transaction)) domain.Transaction {
		out := domain.Transaction{ID: id, AccountID: "checking", Date: today.AddDate(0, 0, days), Desc: id, Amount: money.New(amount, "USD")}
		change(&out)
		return out
	}
	waits := 0
	for _, one := range []struct {
		t     domain.Transaction
		waits bool
	}{
		{row("filed", -1, -1_00, func(x *domain.Transaction) { x.CategoryID = "food" }), false},
		{row("open", -2, -2_00, func(*domain.Transaction) {}), true},
		{row("after today", 20, -3_00, func(*domain.Transaction) {}), true},
		{row("gone", -3, -4_00, func(x *domain.Transaction) { x.CategoryID = "gone" }), true},
		{row("half", -4, -5_00, func(x *domain.Transaction) { x.TransferAccountID = "savings" }), true},
		{row("part gone", -8, -9_00, func(x *domain.Transaction) {
			x.Splits = []domain.CategorySplit{{CategoryID: "food", Amount: money.New(-4_00, "USD")}, {CategoryID: "gone", Amount: money.New(-5_00, "USD")}}
		}), true},
		{row("stated", -5, 6_00, func(x *domain.Transaction) { x.BalanceCheckpointAt = time.Unix(1, 0) }), false},
		{row(domain.AdjustmentPrefix+"1", -6, 7_00, func(*domain.Transaction) {}), false},
		{row("tagged", -7, -8_00, func(x *domain.Transaction) { x.CategoryID, x.Tags = "food", []string{reviewqueue.ReviewTag} }), true},
	} {
		kerneltest.Seed(t, f, kernel.Transactions, one.t)
		if one.waits {
			waits++
		}
		review, err := transactions.New(f.Kernel).Review(t.Context(), transactions.View{Time: transactions.Time{Kind: transactions.AllDays}, Review: transactions.AllWaiting})
		if err != nil {
			t.Fatal(err)
		}
		home, err := dashboard.New(f.Kernel).Page(t.Context(), dashboard.View{})
		if err != nil {
			t.Fatal(err)
		}
		counted := 0
		for _, need := range home.Needs {
			if need.Kind == dashboard.NeedReview {
				counted = need.Count
			}
		}
		if review.Count != waits || counted != waits {
			t.Errorf("with %q: Review lists %d and Home counts %d, want %d", one.t.ID, review.Count, counted, waits)
		}
	}
}
