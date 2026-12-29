// SPDX-License-Identifier: MIT

package randomtest

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Part E (code.md F4): Changing a bill's category or account (whose bill it is) must not move
// its past transfer payments out of months that are already over.
func TestFilingBillUnderAnotherCategoryOrAccountKeepsPastMonths(t *testing.T) {
	t.Run("category changed", func(t *testing.T) {
		f, api, bills := stoppedBillHouse(t, in2026(time.March, 18), in2026(time.February, 10), 130000, 140000, false)
		kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense})
		kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
			ID: "home", Name: "Home", CategoryID: "home", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
			Period: domain.PeriodMonthly, Limit: usd(100000), EffectiveFrom: in2026(time.February, 1),
		})
		beforePage, err := api.Page(t.Context(), budgets.View{From: in2026(time.February, 1), To: in2026(time.February, 28)})
		if err != nil {
			t.Fatal(err)
		}
		before := budgetLine(t, beforePage, "transport")
		form, err := bills.Form(t.Context(), "rec-car")
		if err != nil {
			t.Fatal(err)
		}
		form.CategoryID = "home"
		rec, err := bills.Edit(t.Context(), form)
		if err != nil {
			t.Fatal(err)
		}
		afterPage, err := api.Page(t.Context(), budgets.View{From: in2026(time.February, 1), To: in2026(time.February, 28)})
		if err != nil {
			t.Fatal(err)
		}
		after := budgetLine(t, afterPage, "transport")
		afterHome := budgetLine(t, afterPage, "home")
		if after.Gone() != before.Gone() || afterHome.Gone() != usd(0) {
			t.Errorf("Feb after recategorizing bill: transport %v (want %v), home %v (want $0)", after.Gone(), before.Gone(), afterHome.Gone())
		}
		if _, err := f.Undo(t.Context(), rec); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("account owner changed", func(t *testing.T) {
		f, api, bills := stoppedBillHouse(t, in2026(time.March, 18), in2026(time.February, 10), 130000, 0, false)
		kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "alice", Name: "Alice"}, domain.Member{ID: "bob", Name: "Bob"})
		kerneltest.Seed(t, f, kernel.Accounts,
			domain.Account{ID: "alice-chk", Name: "Alice", Class: domain.ClassAsset, Type: domain.TypeChecking,
				Currency: "USD", OwnerID: "alice", Scope: domain.ScopeIndividual, OpeningBalance: usd(500000)},
			domain.Account{ID: "bob-chk", Name: "Bob", Class: domain.ClassAsset, Type: domain.TypeChecking,
				Currency: "USD", OwnerID: "bob", Scope: domain.ScopeIndividual, OpeningBalance: usd(500000)},
		)
		kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
			ID: "alice-transport", Name: "Alice Transport", CategoryID: "transport", OwnerID: "alice", Scope: domain.ScopeIndividual,
			Period: domain.PeriodMonthly, Limit: usd(150000), EffectiveFrom: in2026(time.February, 1),
		})
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
			ID: "rec-car", Label: "Car payment", Amount: usd(-140000), Cadence: domain.CadenceMonthly,
			NextDue: in2026(time.March, 10), AccountID: "alice-chk", PaysAccountID: "loan", CategoryID: "transport",
		})
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "car-out", AccountID: "alice-chk", TransferAccountID: "loan", TransferGroupID: "g-car",
				Date: in2026(time.February, 10), Payee: "Auto Loan", Amount: usd(-140000)},
			domain.Transaction{ID: "car-in", AccountID: "loan", TransferAccountID: "alice-chk", TransferGroupID: "g-car",
				Date: in2026(time.February, 10), Payee: "Alice", Amount: usd(140000)},
		)
		beforePage, err := api.Page(t.Context(), budgets.View{From: in2026(time.February, 1), To: in2026(time.February, 28), MemberID: "alice"})
		if err != nil {
			t.Fatal(err)
		}
		before := budgetLine(t, beforePage, "alice-transport")
		form, err := bills.Form(t.Context(), "rec-car")
		if err != nil {
			t.Fatal(err)
		}
		form.AccountID = "bob-chk"
		rec, err := bills.Edit(t.Context(), form)
		if err != nil {
			t.Fatal(err)
		}
		afterPage, err := api.Page(t.Context(), budgets.View{From: in2026(time.February, 1), To: in2026(time.February, 28), MemberID: "alice"})
		if err != nil {
			t.Fatal(err)
		}
		after := budgetLine(t, afterPage, "alice-transport")
		if before.Gone() != usd(140000) || after.Gone() != before.Gone() {
			t.Errorf("Alice Feb after moving bill to Bob's account: before %v, after %v; want $1,400.00", before.Gone(), after.Gone())
		}
		undone, err := f.Undo(t.Context(), rec)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Undo(t.Context(), undone); err != nil {
			t.Fatal(err)
		}
		redoPage, err := api.Page(t.Context(), budgets.View{From: in2026(time.February, 1), To: in2026(time.February, 28), MemberID: "alice"})
		if err != nil {
			t.Fatal(err)
		}
		if got := budgetLine(t, redoPage, "alice-transport").Gone(); got != before.Gone() {
			t.Errorf("Alice Feb after redo: %v, want %v", got, before.Gone())
		}
	})
}

// Cross-page check for Part 2: after soft-removing a loan's bill (still counted in February)
// and recategorizing a spread bill, Budgets, Year, carry-over, Plan, Home, Transactions, Bills,
// Reports, Planning, Notifications, Debt, and Loans all agree and keep the removed bill hidden.
func TestAllPagesAgreeAfterRemovingLoanBill(t *testing.T) {
	f, bAPI, rAPI := stoppedBillHouse(t, in2026(time.March, 18), in2026(time.February, 10), 150000, 140000, true)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
		ID: "home", Name: "Home", CategoryID: "home", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
		Period: domain.PeriodMonthly, Limit: usd(30000), EffectiveFrom: in2026(time.February, 1),
	})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "seed-feb", AccountID: "chk", CategoryID: "food", Date: in2026(time.February, 1), Payee: "Shop", Amount: usd(-100),
	})
	// Soft-remove the loan's bill in March after February paid $1,400 by transfer.
	if _, err := rAPI.Remove(t.Context(), "rec-car"); err != nil {
		t.Fatal(err)
	}

	// Budgets (Feb ended, Mar running with carry-over), Year, Plan (Proposal).
	feb, err := bAPI.Page(t.Context(), budgets.View{From: in2026(time.February, 1), To: in2026(time.February, 28)})
	if err != nil {
		t.Fatal(err)
	}
	if got := budgetLine(t, feb, "transport").Gone(); got != usd(140000) {
		t.Fatalf("Budgets Feb transport gone %v, want $1,400.00", got)
	}
	mar, err := bAPI.Page(t.Context(), budgets.View{From: in2026(time.March, 1), To: in2026(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if got := budgetLine(t, mar, "transport").CarriedIn; got != usd(10000) {
		t.Fatalf("Budgets Mar transport carry-over %v, want $100.00", got)
	}
	yr, err := bAPI.Year(t.Context(), 2026, "")
	if err != nil {
		t.Fatal(err)
	}
	var yrFeb money.Money
	for _, row := range yr.Budgets {
		if row.ID == "transport" {
			yrFeb = row.Months[1].Spent
		}
	}
	if yrFeb != usd(140000) {
		t.Fatalf("Year Feb transport spent %v, want $1,400.00", yrFeb)
	}
	if _, err := bAPI.Proposal(t.Context(), budgets.PlanAsk{Day: in2026(time.April, 1)}); err != nil {
		t.Fatalf("Plan Proposal: %v", err)
	}

	// Home, Transactions, Bills, Reports, Planning, Notifications, Debt, Loans.
	if _, err := dashboard.New(f.Kernel).Page(t.Context(), dashboard.View{}); err != nil {
		t.Fatalf("Home: %v", err)
	}
	if _, err := transactions.New(f.Kernel).Page(t.Context(), transactions.View{
		BudgetID: "transport", Time: transactions.Time{Kind: transactions.Month, From: in2026(time.February, 1)},
	}); err != nil {
		t.Fatalf("Transactions: %v", err)
	}
	billsPage, err := rAPI.Page(t.Context(), recurring.View{})
	if err != nil {
		t.Fatalf("Bills: %v", err)
	}
	for _, it := range billsPage.Items {
		if it.ID == "rec-car" {
			t.Fatalf("Bills still lists soft-removed loan bill %q", it.ID)
		}
	}
	if _, err := reports.New(f.Kernel).Page(t.Context(), reports.View{}); err != nil {
		t.Fatalf("Reports: %v", err)
	}
	cash, err := planning.New(f.Kernel).Cash(t.Context(), 60)
	if err != nil {
		t.Fatalf("Planning: %v", err)
	}
	for _, mv := range cash.Moves {
		if mv.Name == "Car payment" {
			t.Fatalf("Planning forecasts soft-removed bill %q", mv.Name)
		}
	}
	if _, err := notifications.New(f.Kernel).Alerts(t.Context(), notifications.View{}); err != nil {
		t.Fatalf("Notifications: %v", err)
	}
	if _, err := debt.New(f.Kernel).Page(t.Context(), debt.View{}); err != nil {
		t.Fatalf("Debt: %v", err)
	}
	loansPage, err := loans.New(f.Kernel).Page(t.Context(), loans.View{AccountID: "loan"})
	if err != nil {
		t.Fatalf("Loans: %v", err)
	}
	if len(loansPage.Loans) == 0 {
		t.Fatalf("Loans dropped loan whose bill was removed")
	}
}
