// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestSpendUnionAttributedContribution(t *testing.T) {
	usd := func(c int64) money.Money { return money.New(c, "USD") }
	day := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	cats := []domain.Category{
		{ID: "food", Name: "Food", Kind: domain.KindExpense},
		{ID: "produce", Name: "Produce", ParentID: "food", Kind: domain.KindExpense},
		{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
	}
	foodBudget := domain.Budget{ID: "b-food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(500_00)}
	funBudget := domain.Budget{ID: "b-fun", Name: "Fun", CategoryID: "fun", Period: domain.PeriodMonthly, Limit: usd(200_00)}
	tripBudget := domain.Budget{ID: "b-trip", Name: "Trip", TrackedTags: []string{"trip"}, Period: domain.PeriodMonthly, Limit: usd(300_00)}
	union := PrepareSpendUnion(cats, []domain.Budget{foodBudget, funBudget, tripBudget})

	t.Run("split with two parts for same budget sums both", func(t *testing.T) {
		txn := domain.Transaction{
			ID: "s1", Date: day, Amount: usd(-100_00),
			Splits: []domain.CategorySplit{
				{CategoryID: "food", Amount: usd(-60_00)},
				{CategoryID: "produce", Amount: usd(-40_00)},
			},
		}
		got, ok, issues := union.AttributedContribution(txn)
		if !ok || len(issues) > 0 {
			t.Fatalf("ok=%v issues=%v", ok, issues)
		}
		if got["b-food"] != usd(100_00) || len(got) != 1 {
			t.Errorf("AttributedContribution = %v, want map[b-food:$100.00]", got)
		}
		total, _, _ := union.Contribution(txn)
		if got["b-food"] != total {
			t.Errorf("attributed %v != Contribution %v", got["b-food"], total)
		}
	})

	t.Run("split across two budgets attributes each part once", func(t *testing.T) {
		txn := domain.Transaction{
			ID: "s2", Date: day, Amount: usd(-75_00),
			Splits: []domain.CategorySplit{
				{CategoryID: "food", Amount: usd(-45_00)},
				{CategoryID: "fun", Amount: usd(-30_00)},
			},
		}
		got, ok, issues := union.AttributedContribution(txn)
		if !ok || len(issues) > 0 {
			t.Fatalf("ok=%v issues=%v", ok, issues)
		}
		if got["b-food"] != usd(45_00) || got["b-fun"] != usd(30_00) || len(got) != 2 {
			t.Errorf("AttributedContribution = %v, want food=$45 fun=$30", got)
		}
	})

	t.Run("tag wins over category for whole transaction", func(t *testing.T) {
		txn := domain.Transaction{
			ID: "t1", Date: day, CategoryID: "food", Tags: []string{"trip"}, Amount: usd(-80_00),
		}
		got, ok, issues := union.AttributedContribution(txn)
		if !ok || len(issues) > 0 {
			t.Fatalf("ok=%v issues=%v", ok, issues)
		}
		if got["b-trip"] != usd(80_00) || len(got) != 1 {
			t.Errorf("AttributedContribution = %v, want map[b-trip:$80.00]", got)
		}
	})
}
