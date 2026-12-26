// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestCarLoanTransferPaymentsClearBudgetCommittedHoldback(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.December, 26, 12, 0, 0, 0, time.UTC))
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "cat-transport", Name: "Transportation", Kind: domain.KindExpense},
		domain.Category{ID: "cat-autoloan", Name: "Auto loans", Kind: domain.KindExpense, ParentID: "cat-transport"},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: budgets.Shared},
		domain.Account{ID: "car-m", Name: "Marcus Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OwnerID: budgets.Shared},
		domain.Account{ID: "car-p", Name: "Priya Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OwnerID: budgets.Shared},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "bud-transport", Name: "Transportation", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, CategoryID: "cat-transport", Period: domain.PeriodMonthly, Limit: usd(130000)},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "rec-carpay-m", Label: "Car payment (Marcus)", Amount: usd(-62000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-autoloan", Autopost: true},
		domain.Recurring{ID: "rec-carpay-p", Label: "Car payment (Priya)", Amount: usd(-48000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-autoloan", Autopost: true},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "tx-cm-out", AccountID: "chk", TransferAccountID: "car-m", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Marcus)", Amount: usd(-62000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tx-cm-in", AccountID: "car-m", TransferAccountID: "chk", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Marcus)", Amount: usd(62000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tx-cp-out", AccountID: "chk", TransferAccountID: "car-p", Date: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Priya)", Amount: usd(-48000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tx-cp-in", AccountID: "car-p", TransferAccountID: "chk", Date: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Priya)", Amount: usd(48000), Source: domain.TxnSourceRecurring},
	)
	page, err := api.Page(t.Context(), budgets.View{
		From: time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC),
		To:   time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Budgets) != 1 {
		t.Fatalf("got %d budgets, want 1", len(page.Budgets))
	}
	if page.Budgets[0].BillsDue.Amount != usd(0) {
		t.Errorf("Transportation BillsDue = %v, want $0 after both car loan transfer payments posted", page.Budgets[0].BillsDue.Amount)
	}
	if page.Budgets[0].Free != usd(20000) {
		t.Errorf("Transportation Free = %v, want $200 (transfer-paid $1,100 must never jump back into Free)", page.Budgets[0].Free)
	}
	if page.Budgets[0].PerDay != usd(20000/6) {
		t.Errorf("Transportation PerDay = %v, want %v ($200 over 6 remaining days)", page.Budgets[0].PerDay, usd(20000/6))
	}
	// View spans Dec 1..Jan 1 inclusive: $200 free in Dec + 1/31 of Jan's $200 ($6.45) = $206.45.
	if page.Opening.Left.Amount != usd(20645) {
		t.Errorf("Opening.Left = %v, want $206.45 (must not count transfer-paid $1,100 as free)", page.Opening.Left.Amount)
	}
	if page.Whole == nil {
		t.Fatalf("expected non-nil Whole summary on current month")
	}
	if page.Whole.Bills.Amount != usd(0) {
		t.Errorf("Whole.Bills = %v, want $0 after both car loan transfer payments posted", page.Whole.Bills.Amount)
	}
}
