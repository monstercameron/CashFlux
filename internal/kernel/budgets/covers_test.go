// SPDX-License-Identifier: MIT

package budgets_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// A cover formula with bills_due counts what is still open and not what somebody has paid.
func TestCoverFormulasLeavePaidBillsOut(t *testing.T) {
	f, api := household(t)
	bill := func(id string, amount int64) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, Amount: usd(-amount), Cadence: domain.CadenceMonthly, NextDue: date(time.February, 28)}
	}
	kerneltest.Seed(t, f, kernel.Recurring, bill("paid", 3000), bill("open", 2000))
	f.Store.Write(t, "appkv", bills.PaidKey, `{"recurring:paid|2026-02-28":1}`)
	b := stored(t, f, "dining-budget")
	b.RecurringCover = &domain.RecurringCover{AmountFormula: "bills_due", Sources: []domain.CoverShare{{BudgetID: "fun-budget", Weight: 1}}}
	kerneltest.Seed(t, f, kernel.Budgets, b)
	if receipt, err := api.ApplyStandingCovers(t.Context()); err != nil || len(receipt.Notices) != 0 {
		t.Fatalf("got %+v, %v", receipt.Notices, err)
	}
	check(t, limits(t, f, time.February), map[string]int64{"groceries-budget": 40000, "dining-budget": 22000, "fun-budget": 8000})
}

// The car budget allows $200, got $15 from January, and in February paid $90 for the loan by transfer, $100 for
// gas, which is a category below its own, and $50 for a wash: $240, so $25 over. A cover formula of another
// budget sees the figures of the Budgets page, and not only the $50 in the category itself.
func TestCoverFormulasSeeABudgetAsItsPageDoes(t *testing.T) {
	for formula, want := range map[string]int64{"budget_car_spent": 24000, "budget_car_over": 2500, "budget_car_limit": 21500, "0 - budget_car_remaining": 2500, "round(budget_car_percent)": 11200} {
		t.Run(formula, func(t *testing.T) {
			f, api := household(t)
			kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "car", Name: "Car", Kind: domain.KindExpense}, domain.Category{ID: "gas", Name: "Gas", Kind: domain.KindExpense, ParentID: "car"})
			kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "loan", Name: "Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD"})
			kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "loan", Label: "Car loan", Amount: usd(-9000), Cadence: domain.CadenceMonthly, NextDue: date(time.March, 10), AccountID: "checking", CategoryID: "car"})
			january := date(time.January, 1)
			kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "car", Name: "Car", CategoryID: "car", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly,
				Limit: usd(20000), Rollover: true, RolloverStart: january, EffectiveFrom: january})
			kerneltest.Seed(t, f, kernel.Transactions,
				spend("january", "car", date(time.January, 9), 18500), spend("gas", "gas", date(time.February, 9), 10000), spend("wash", "car", date(time.February, 12), 5000),
				domain.Transaction{ID: "out", AccountID: "checking", TransferAccountID: "loan", Date: date(time.February, 10), Desc: "Car loan", Amount: usd(-9000)},
				domain.Transaction{ID: "in", AccountID: "loan", TransferAccountID: "checking", Date: date(time.February, 10), Desc: "Car loan", Amount: usd(9000)})
			b := stored(t, f, "dining-budget")
			b.RecurringCover = &domain.RecurringCover{AmountFormula: formula, Sources: []domain.CoverShare{{BudgetID: "groceries-budget", Weight: 1}}}
			kerneltest.Seed(t, f, kernel.Budgets, b)
			before := f.Store.Dump()
			receipt, err := api.ApplyStandingCovers(t.Context())
			if err != nil || len(receipt.Notices) != 0 {
				t.Fatalf("got %+v, %v", receipt.Notices, err)
			}
			check(t, limits(t, f, time.February), map[string]int64{"groceries-budget": 40000 - want, "dining-budget": 20000 + want, "fun-budget": 10000, "car": 20000})
			if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Errorf("Undo is not exact: %v", err)
			}
		})
	}
}

// A formula that names a budget for good works with whatever that budget is called today, and does nothing without it.
func TestCoverFormulasStayWithTheirBudget(t *testing.T) {
	for id, want := range map[string]int64{"fun-budget": 10000, "gone": 0} {
		t.Run(id, func(t *testing.T) {
			f, api := household(t)
			b := stored(t, f, "dining-budget")
			name := figures.RecordsOf(engineenv.Data{Budgets: []domain.Budget{{ID: id, Name: "Earlier"}}})[0].Kept("limit")
			b.RecurringCover = &domain.RecurringCover{AmountFormula: name, Sources: []domain.CoverShare{{BudgetID: "groceries-budget", Weight: 1}}}
			kerneltest.Seed(t, f, kernel.Budgets, b)
			receipt, err := api.ApplyStandingCovers(t.Context())
			if err != nil || (len(receipt.Notices) == 0) != (want > 0) {
				t.Fatalf("got %+v, %v", receipt.Notices, err)
			}
			check(t, limits(t, f, time.February), map[string]int64{"groceries-budget": 40000 - want, "dining-budget": 20000 + want, "fun-budget": 10000})
		})
	}
}
