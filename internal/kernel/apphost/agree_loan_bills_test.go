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

// loanBill is a bill of the loan "loan" in one of the categories "home" and "food", or in none.
type loanBill struct {
	id, category string
	amount       int64
	due          time.Time
}

// loanWithBills opens a household with a loan, bills for it, and a budget for "home" and for "food".
func loanWithBills(t *testing.T, now *time.Time, home, food int64, every domain.RecurringCadence, list ...loanBill) *Host {
	t.Helper()
	h, _, _ := openLoanApp(t, func() time.Time { return *now }, []domain.Account{
		{ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(20_000_00, "USD")},
		{ID: "loan", Name: "Loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: money.New(-90_000_00, "USD")},
	}, nil, nil)
	edited(t, h.Kernel, func(tx *kernel.Tx) error {
		for id, limit := range map[string]int64{"home": home, "food": food} {
			if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: id, Name: id, Kind: domain.KindExpense}); err != nil {
				return err
			}
			if err := kernel.Put(tx, kernel.Budgets, domain.Budget{ID: id, Name: id, CategoryID: id, Period: domain.PeriodMonthly, Limit: money.New(limit, "USD"),
				Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, EffectiveFrom: utcOn(2026, 1, 1)}); err != nil {
				return err
			}
		}
		return nil
	})
	for _, bill := range list {
		answered(h.Recurring.Add(t.Context(), recurring.Draft{ID: bill.id, Name: "Bill " + bill.id, Amount: money.New(-bill.amount, "USD"), Cadence: every,
			NextDue: bill.due, AccountID: "checking", CategoryID: bill.category, PaysAccountID: "loan"}))(t)
	}
	return h
}

// paidFrom is what each budget of a month says that transfers paid, with how many of the budgets hold as Health counts them.
func paidFrom(t *testing.T, h *Host, month time.Time) (home, food int64, kept int) {
	t.Helper()
	page := answered(h.Budgets.Page(t.Context(), budgets.View{From: month, To: utcOn(month.Year(), month.Month()+1, 0)}))(t)
	for _, line := range page.Budgets {
		if line.ID == "home" {
			home = line.PaidByTransfer.Amount
		} else {
			food = line.PaidByTransfer.Amount
		}
	}
	return home, food, answered(h.Health.Page(t.Context()))(t).Budgets.Kept
}

// A loan is paid with two bills in two budgets, $900.00 of 1,000 and $150.00 of 200. Health took both payments out of each of
// them, so that both were over, also when the second bill is in no budget.
func TestEachBillOfALoanIsInItsOwnBudget(t *testing.T) {
	for _, second := range []string{"food", ""} {
		now := utcOn(2026, 1, 5).Add(12 * time.Hour)
		h := loanWithBills(t, &now, 1_000_00, 200_00, domain.CadenceMonthly, loanBill{"large", "home", 900_00, utcOn(2026, 1, 10)}, loanBill{"small", second, 150_00, utcOn(2026, 1, 12)})
		for _, bill := range []recurring.Payment{{ID: "large", Due: utcOn(2026, 1, 10)}, {ID: "small", Due: utcOn(2026, 1, 12)}} {
			now = bill.Due.Add(12 * time.Hour)
			answered(h.Recurring.Pay(t.Context(), bill))(t)
		}
		want := map[string]int64{"food": 150_00}[second]
		if home, food, kept := paidFrom(t, h, utcOn(2026, 1, 1)); home != 900_00 || food != want || kept != 2 {
			t.Errorf("the second bill in %q: home paid %d, food %d, and %d of 2 budgets hold, want 90000, %d and 2", second, home, food, kept, want)
		}
	}
}
