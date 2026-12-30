// SPDX-License-Identifier: MIT

package transactions

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestOpenCountsMatchesGroupOpenCount checks that openCounts agrees with groupOpenCount for every
// group across categories (including parent/child, unknown, empty, splits), accounts (including
// arriving transfers, billed debt expenses, debt payment links), and shops, in both a small
// household and a larger one.
func TestOpenCountsMatchesGroupOpenCount(t *testing.T) {
	usd := func(cents int64) money.Money { return money.New(cents, "USD") }
	today := time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC)

	seedHousehold := func(t *testing.T, extra int) *kerneltest.Fixture {
		t.Helper()
		f := kerneltest.New(t)
		kerneltest.Seed(t, f, kernel.Members,
			domain.Member{ID: "alex", Name: "Alex"},
			domain.Member{ID: "sam", Name: "Sam"},
		)
		kerneltest.Seed(t, f, kernel.Accounts,
			domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
			domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"},
			domain.Account{ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD"},
		)
		kerneltest.Seed(t, f, kernel.Categories,
			domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
			domain.Category{ID: "groceries", Name: "Groceries", ParentID: "food", Kind: domain.KindExpense},
			domain.Category{ID: "dining", Name: "Dining", ParentID: "food", Kind: domain.KindExpense},
			domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
			domain.Category{ID: "pay", Name: "Pay", Kind: domain.KindIncome},
		)
		rows := []domain.Transaction{
			{ID: "split-both", AccountID: "chk", Date: today.AddDate(0, 0, -1), Payee: "Market", Amount: usd(-30_00),
				Splits: []domain.CategorySplit{{CategoryID: "food", Amount: usd(-10_00)}, {CategoryID: "groceries", Amount: usd(-20_00)}}},
			{ID: "split-cross", AccountID: "chk", Date: today.AddDate(0, 0, -2), Payee: "Mall", Amount: usd(-40_00), MemberIDs: []string{"alex"},
				Splits: []domain.CategorySplit{{CategoryID: "dining", Amount: usd(-15_00)}, {CategoryID: "fun", Amount: usd(-25_00)}}},
			{ID: "billed-debt", AccountID: "chk", BillAccountID: "card", Date: today.AddDate(0, 0, -3), Payee: "Card Fee", CategoryID: "fun", Amount: usd(-12_00)},
			{ID: "linked-debt", AccountID: "chk", Date: today.AddDate(0, 0, -4), Payee: "Card Payment", CategoryID: "fun", Amount: usd(-50_00)},
			{ID: "no-cat", AccountID: "chk", Date: today.AddDate(0, 0, -5), Payee: "Mystery", Amount: usd(-7_00)},
			{ID: "gone-cat", AccountID: "sav", Date: today.AddDate(0, 0, -6), Payee: "Old", CategoryID: "deleted", Amount: usd(-8_00)},
			{ID: "unnamed", AccountID: "sav", Date: today.AddDate(0, 0, -7), Amount: usd(-3_00)},
			{ID: "xfer-out", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "g1", Date: today.AddDate(0, 0, -8), Amount: usd(-100_00)},
			{ID: "xfer-in", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "g1", Date: today.AddDate(0, 0, -8), Amount: usd(100_00)},
			{ID: "corr", AccountID: "chk", Date: today.AddDate(0, 0, -9), Payee: "Adjust", Amount: usd(5_00), Tags: []string{domain.BalanceCheckpointTag}},
		}
		for i := range extra {
			cat := []string{"food", "groceries", "dining", "fun", "pay", "", "deleted"}[i%7]
			acct := []string{"chk", "sav", "card"}[i%3]
			amt := usd(-int64(100 + (i%20)*150))
			if cat == "pay" {
				amt = usd(int64(1000 + (i%5)*500))
			}
			member := []string{"alex", "sam"}[i%2]
			rows = append(rows, domain.Transaction{
				ID:         fmt.Sprintf("r-%04d", i),
				AccountID:  acct,
				Date:       today.AddDate(0, 0, -(i % 120)),
				Payee:      fmt.Sprintf("Shop %02d", i%35),
				CategoryID: cat,
				MemberIDs:  []string{member},
				Amount:     amt,
				Cleared:    i%2 == 0,
			})
		}
		kerneltest.Seed(t, f, kernel.Transactions, rows...)
		kerneltest.Seed(t, f, kernel.DebtPayments, domain.DebtPaymentLink{
			ID: "dp1", DebtAccountID: "card", TransactionIDs: []string{"linked-debt"},
		})
		return f
	}

	minAmt := usd(10_00)
	views := []struct {
		name string
		v    View
	}{
		{"month", View{}},
		{"allDays", View{Time: Time{Kind: AllDays}}},
		{"search", View{Time: Time{Kind: AllDays}, Search: "shop"}},
		{"minAmount", View{Time: Time{Kind: AllDays}, Min: &minAmt}},
		{"category", View{Time: Time{Kind: AllDays}, CategoryIDs: []string{"food", "fun"}}},
		{"account", View{Time: Time{Kind: AllDays}, AccountIDs: []string{"chk"}}},
		{"member", View{Time: Time{Kind: AllDays}, MemberIDs: []string{"alex"}}},
		{"cleared", View{Time: Time{Kind: AllDays}, State: Cleared}},
		{"flowOut", View{Time: Time{Kind: AllDays}, Flow: Out}},
	}

	for _, tc := range []struct {
		name  string
		extra int
	}{
		{"sample", 40},
		{"large", 1500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := seedHousehold(t, tc.extra)
			if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
				b, err := readBooks(r, f.Now())
				if err != nil {
					return struct{}{}, err
				}
				checked := 0
				for _, by := range []By{ByShop, ByCategory, ByAccount} {
					for _, vc := range views {
						v := vc.v
						v.By = by
						fl, err := b.filterOf(v)
						if err != nil {
							return struct{}{}, err
						}
						hits, err := fl.find(fl.days.has)
						if err != nil {
							return struct{}{}, err
						}
						groups, err := fl.groups(hits)
						if err != nil {
							return struct{}{}, err
						}
						got, err := fl.openCounts(hits, groups)
						if err != nil {
							return struct{}{}, err
						}
						for _, g := range groups {
							if len(g.hits) <= groupLimit {
								continue
							}
							want, err := fl.groupOpenCount(g)
							if err != nil {
								return struct{}{}, err
							}
							checked++
							if got[g.id] != want {
								t.Errorf("%s/%s/%s group %q (%q): openCounts=%d, groupOpenCount=%d",
									tc.name, by, vc.name, g.id, g.name, got[g.id], want)
							}
						}
					}
				}
				if checked == 0 {
					t.Errorf("%s: no groups exceeded groupLimit", tc.name)
				}
				return struct{}{}, nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
