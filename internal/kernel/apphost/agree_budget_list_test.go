// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The transactions of a budget say what it spent, as Budgets does. They counted $10.00 of next week already, and one cent
// more of a purchase in euros: what is $0.11 together is $0.06 for food and $0.05 for the house.
func TestTheTransactionsOfABudgetSayWhatItSpent(t *testing.T) {
	now := utcOn(2026, 5, 14).Add(12 * time.Hour)
	h, _, _ := openLoanApp(t, func() time.Time { return now }, []domain.Account{
		{ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		{ID: "euros", Name: "Euros", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR"},
	}, nil, map[string]float64{"EUR": 1.1}) // float: a rate as it is quoted
	edited(t, h.Kernel, func(tx *kernel.Tx) error {
		for _, id := range []string{"food", "home"} {
			if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: id, Name: id, Kind: domain.KindExpense}); err != nil {
				return err
			}
		}
		if err := kernel.Put(tx, kernel.Budgets, domain.Budget{ID: "budget", Name: "Home", CategoryID: "home", Period: domain.PeriodMonthly,
			Limit: money.New(500_00, "USD"), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID}); err != nil {
			return err
		}
		line := func(id string) domain.CategorySplit {
			return domain.CategorySplit{CategoryID: id, Amount: money.New(-5, "EUR")}
		}
		for _, row := range []domain.Transaction{
			{ID: "now", AccountID: "checking", Date: utcOn(2026, 5, 3), Amount: money.New(-1_00, "USD"), CategoryID: "home"},
			{ID: "ahead", AccountID: "checking", Date: utcOn(2026, 5, 20), Amount: money.New(-10_00, "USD"), CategoryID: "home"},
			{ID: "abroad", AccountID: "euros", Date: utcOn(2026, 5, 4), Amount: money.New(-10, "EUR"), Splits: []domain.CategorySplit{line("food"), line("home")}},
		} {
			if err := kernel.Put(tx, kernel.Transactions, row); err != nil {
				return err
			}
		}
		return nil
	})
	page := answered(h.Budgets.Page(t.Context(), budgets.View{From: utcOn(2026, 5, 1), To: utcOn(2026, 5, 31)}))(t)
	list := answered(h.Transactions.Page(t.Context(), transactions.View{BudgetID: "budget", Time: transactions.Time{Kind: transactions.Month, From: utcOn(2026, 5, 1)}}))(t)
	if spent, said := page.Budgets[0].Spent, list.Answer.Spent.Amount; spent.Amount != 1_05 || said != spent {
		t.Errorf("Budgets says %v and the transactions %v, want 1.05", spent, said)
	}
	if list.Count != 3 {
		t.Errorf("%d transactions, want 3 with the one of a later day", list.Count)
	}
}
