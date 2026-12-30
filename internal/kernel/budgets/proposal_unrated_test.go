// SPDX-License-Identifier: MIT

package budgets_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Code F2: a missing exchange rate on a transfer-paid bill in last month must leave
// ProposalRow.Spent nil and name the missing currency rather than showing a partial sum.
func TestProposalSpentLastMonthMissingRate(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.December, 10, 12, 0, 0, 0, time.UTC))
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "auto", Name: "Auto", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk-eur", Name: "EUR Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "EUR", OwnerID: budgets.Shared},
		domain.Account{ID: "loan-eur", Name: "EUR Loan", Type: domain.TypeLoan, Class: domain.ClassLiability, Currency: "EUR", OwnerID: budgets.Shared},
		domain.Account{ID: "chk-usd", Name: "USD Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "auto", Name: "Auto", CategoryID: "auto", Period: domain.PeriodMonthly, Limit: usd(50000), OwnerID: budgets.Shared, Scope: domain.ScopeShared, EffectiveFrom: time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "car", Label: "Car payment", Amount: money.New(-30000, "EUR"), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk-eur", CategoryID: "auto", PaysAccountID: "loan-eur", CreatedAt: time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "nov-gas", AccountID: "chk-usd", CategoryID: "auto", Date: time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC), Amount: usd(-10000)},
		domain.Transaction{ID: "nov-car-out", AccountID: "chk-eur", TransferAccountID: "loan-eur", Date: time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment", Amount: money.New(-30000, "EUR")},
		domain.Transaction{ID: "nov-car-in", AccountID: "loan-eur", TransferAccountID: "chk-eur", Date: time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment", Amount: money.New(30000, "EUR")},
	)
	prop, err := api.Proposal(t.Context(), budgets.PlanAsk{Day: time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC), Start: budgets.StartNow})
	if err != nil {
		t.Fatal(err)
	}
	if len(prop.Rows) != 1 {
		t.Fatalf("rows = %+v, want 1", prop.Rows)
	}
	row := prop.Rows[0]
	if row.Spent != nil || !slices.Contains(row.Missing, "EUR") {
		t.Errorf("row Spent=%v Missing=%v, want Spent=nil and Missing containing EUR", row.Spent, row.Missing)
	}
}
