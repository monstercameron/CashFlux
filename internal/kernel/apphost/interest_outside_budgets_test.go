// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The payment of a loan is in the budget of its bill with the interest in it, so nobody is told that no budget counts the interest.
func TestInterestThatABudgetCountsWithThePaymentIsNotOutsideTheBudgets(t *testing.T) {
	now := utcOn(2026, 3, 10).Add(12 * time.Hour)
	apr := 12.0
	h, _, _ := openLoanApp(t, func() time.Time { return now }, []domain.Account{
		{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OpeningBalance: money.New(30_000_00, "USD")},
		{ID: "loan", Name: "Loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeLoan,
			Currency: "USD", OpeningBalance: money.New(-10_000_00, "USD"), InterestRateAPR: &apr, MinPayment: money.New(300_00, "USD"), DueDayOfMonth: 10},
	}, nil, nil)
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.house", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "debt", Name: "Debt", Kind: domain.KindExpense}); err != nil {
			return err
		}
		if err := kernel.Put(tx, kernel.Budgets, domain.Budget{ID: "debt", Name: "Debt", CategoryID: "debt", Period: domain.PeriodMonthly,
			Limit: money.New(1000_00, "USD"), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, EffectiveFrom: utcOn(2026, 3, 1)}); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Recurring, domain.Recurring{ID: "bill", Label: "Loan payment", Amount: money.New(-300_00, "USD"), Cadence: domain.CadenceMonthly,
			NextDue: utcOn(2026, 3, 10), AccountID: "chk", CategoryID: "debt", PaysAccountID: "loan", CreatedAt: utcOn(2026, 3, 1)})
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Recurring.Pay(t.Context(), recurring.Payment{ID: "bill", Due: utcOn(2026, 3, 10)}); err != nil {
		t.Fatal(err)
	}
	page, err := h.Budgets.Page(t.Context(), budgets.View{From: utcOn(2026, 3, 1), To: utcOn(2026, 3, 31)})
	if err != nil {
		t.Fatal(err)
	}
	line := page.Budgets[0]
	if gone := line.Spent.Amount + line.PaidByTransfer.Amount; gone != 300_00 || !page.Unbudgeted.Amount.IsZero() {
		t.Errorf("the budget has %d gone and %v is in no budget (%+v), want 30000 and nothing", gone, page.Unbudgeted.Amount, page.Untracked)
	}
}
