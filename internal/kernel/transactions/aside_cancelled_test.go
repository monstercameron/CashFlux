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

// Nothing is set aside any more for a bill that was cancelled before it was due. A charge that still
// comes is spent from the budget like any other, as Budgets says too.
func TestACancelledBillIsNotPaidFromWhatWasSetAside(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "fun-budget", Name: "Fun", CategoryID: "fun", OwnerID: domain.GroupOwnerID,
		Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(300_00)})
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "club", Label: "Club", Amount: usd(-120_00), Cadence: domain.CadenceYearly,
		NextDue: on(time.March, 10).AddDate(1, 0, 0), AccountID: "checking", CategoryID: "fun", SmoothIntoBudgets: true})
	kerneltest.Seed(t, f, kernel.Transactions, spent("club-paid", "Club", "fun", on(time.March, 10), 120_00))
	view := transactions.View{BudgetID: "fun-budget", Time: transactions.Time{Kind: transactions.Month, From: on(time.March, 1)}}

	answer := func() transactions.Answer {
		t.Helper()
		page, err := api.Page(t.Context(), view)
		if err != nil {
			t.Fatal(err)
		}
		return page.Answer
	}
	if got := answer(); got.Aside == nil || *got.Aside != usd(120_00) {
		t.Fatalf("the bill in use was paid from %v set aside, want $120", got.Aside)
	}
	kerneltest.Seed(t, f, kernel.Cancellations, domain.SubscriptionCancellation{ID: "c", SubName: "Club", CancelledOn: on(time.February, 10)})
	if got := answer(); got.Aside != nil || got.Spent.Amount != usd(221_00) {
		t.Errorf("the cancelled bill: spent %v, from aside %v, want $221 with the $101 of others, and nothing", got.Spent.Amount, got.Aside)
	}
}
