// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

func seedGroceriesBudget(t *testing.T, f *kerneltest.Fixture) {
	t.Helper()
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
		ID: "b", Name: "Groceries", CategoryID: "groceries", Limit: usd(500_00),
		Period: domain.PeriodMonthly, OwnerID: domain.GroupOwnerID,
	})
}

// TestElsewhereWithBudget checks that searching within a budget reports matches on other days.
func TestElsewhereWithBudget(t *testing.T) {
	f, api := household(t)
	seedGroceriesBudget(t, f)
	if p := page(t, api, transactions.View{Search: "whole", BudgetID: "b"}); p.Elsewhere != 1 {
		t.Errorf("elsewhere %d, want 1 (whole-1 of February 10)", p.Elsewhere)
	}
}

// TestCalendarDayWithBudget checks that choosing a day outside the view's default month in the
// calendar still shows transactions counting toward the filtered budget.
func TestCalendarDayWithBudget(t *testing.T) {
	f, api := household(t)
	seedGroceriesBudget(t, f)
	c, err := api.Calendar(t.Context(), transactions.View{BudgetID: "b", Days: []time.Time{on(time.February, 10)}})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Chosen) != 1 {
		t.Errorf("%d rows on February 10, want 1 (whole-1, $40.00)", len(c.Chosen))
	}
}

// TestBudgetDrillDownIncludesFullyRefundedLinkedPair verifies that drilling down into a budget
// period whose only activity is a fully refunded TxnLinkRefundPair shows both the purchase and
// its linked refund while reconciling Answer.Spent to $0.00.
func TestBudgetDrillDownIncludesFullyRefundedLinkedPair(t *testing.T) {
	jan := func(d int) time.Time { return on(time.January, d) }
	cases := []struct {
		name string
		buy  domain.Transaction
		ref  domain.Transaction
	}{
		{
			name: "same category money back refund",
			buy:  spent("buy", "FreshMart", "groceries", jan(5), 60_00),
			ref:  domain.Transaction{ID: "ref", AccountID: "checking", CategoryID: "groceries", Date: jan(7), Payee: "FreshMart", Desc: "FreshMart", Amount: usd(60_00), MoneyBack: true},
		},
		{
			name: "different category linked refund",
			buy:  spent("buy", "FreshMart", "groceries", jan(5), 60_00),
			ref:  domain.Transaction{ID: "ref", AccountID: "checking", CategoryID: "pay", Date: jan(7), Payee: "FreshMart", Desc: "FreshMart", Amount: usd(60_00)},
		},
		{
			name: "split purchase fully refunded",
			buy: domain.Transaction{
				ID: "buy", AccountID: "checking", Date: jan(5), Payee: "Costco", Desc: "Costco", Amount: usd(-100_00),
				Splits: []domain.CategorySplit{
					{CategoryID: "groceries", Amount: usd(-60_00)},
					{CategoryID: "fun", Amount: usd(-40_00)},
				},
			},
			ref: domain.Transaction{ID: "ref", AccountID: "checking", CategoryID: "groceries", Date: jan(7), Payee: "Costco", Desc: "Costco", Amount: usd(100_00), MoneyBack: true},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, api := household(t)
			seedGroceriesBudget(t, f)
			kerneltest.Seed(t, f, kernel.Transactions, tc.buy, tc.ref)
			kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{
				ID: "lnk-refund", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{tc.buy.ID, tc.ref.ID},
			})
			p := page(t, api, transactions.View{
				BudgetID: "b",
				Time:     transactions.Time{Kind: transactions.Month, From: jan(1)},
			})
			same(t, "case", p.Answer.Case, transactions.OneBudget)
			same(t, "count", p.Count, 2)
			same(t, "rows", rowIDs(p), []string{"ref", "buy"})
			same(t, "spent", p.Answer.Spent.Amount, usd(0))
			if tc.buy.HasSplits() && len(p.Groups) > 1 {
				same(t, "split buy amount", p.Groups[1].Rows[0].Amount, usd(-60_00))
				same(t, "split buy mark", p.Groups[1].Rows[0].Mark, transactions.MarkPart)
			}
		})
	}
}

// TestBudgetDrillDownPartialAndExcludedRefunds verifies that partial refunds and refunds excluded
// from reports are not pulled into a budget drill-down alongside an already visible purchase.
func TestBudgetDrillDownPartialAndExcludedRefunds(t *testing.T) {
	jan := func(d int) time.Time { return on(time.January, d) }
	t.Run("partial refund keeps existing behavior", func(t *testing.T) {
		f, api := household(t)
		seedGroceriesBudget(t, f)
		buy := spent("buy", "FreshMart", "groceries", jan(5), 60_00)
		ref := domain.Transaction{ID: "ref", AccountID: "checking", CategoryID: "pay", Date: jan(7), Payee: "FreshMart", Desc: "FreshMart", Amount: usd(20_00)}
		kerneltest.Seed(t, f, kernel.Transactions, buy, ref)
		kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{
			ID: "lnk-partial", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{buy.ID, ref.ID},
		})
		p := page(t, api, transactions.View{
			BudgetID: "b",
			Time:     transactions.Time{Kind: transactions.Month, From: jan(1)},
		})
		same(t, "count", p.Count, 1)
		same(t, "rows", rowIDs(p), []string{"buy"})
		same(t, "spent", p.Answer.Spent.Amount, usd(40_00))
	})
	t.Run("excluded refund is not pulled in", func(t *testing.T) {
		f, api := household(t)
		seedGroceriesBudget(t, f)
		buy := spent("buy", "FreshMart", "groceries", jan(5), 60_00)
		ref := domain.Transaction{ID: "ref", AccountID: "checking", CategoryID: "pay", Date: jan(7), Payee: "FreshMart", Desc: "FreshMart", Amount: usd(60_00), ExcludeFromReports: true}
		kerneltest.Seed(t, f, kernel.Transactions, buy, ref)
		kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{
			ID: "lnk-excl", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{buy.ID, ref.ID},
		})
		p := page(t, api, transactions.View{
			BudgetID: "b",
			Time:     transactions.Time{Kind: transactions.Month, From: jan(1)},
		})
		same(t, "count", p.Count, 1)
		same(t, "rows", rowIDs(p), []string{"buy"})
		same(t, "spent", p.Answer.Spent.Amount, usd(60_00))
	})
}
