// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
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
