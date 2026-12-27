// SPDX-License-Identifier: MIT

package tasks_test

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/money"
)

func seedManyTasks(tb testing.TB, f *kerneltest.Fixture, count int) {
	tb.Helper()
	today := f.Today()
	priorities := []domain.TaskPriority{domain.PriorityHigh, domain.PriorityMedium, domain.PriorityLow}
	rows := make([]domain.Task, count)
	for i := range count {
		status := domain.StatusOpen
		var doneAt time.Time
		if i%5 < 2 {
			status = domain.StatusDone
			doneAt = today.AddDate(0, 0, -(i % 90))
		}
		rows[i] = domain.Task{
			ID:       fmt.Sprintf("t%04d", i),
			Title:    fmt.Sprintf("Task %d", i+1),
			Status:   status,
			Priority: priorities[i%len(priorities)],
			Due:      today.AddDate(0, 0, (i%90)-30),
			DoneAt:   doneAt,
		}
	}
	kerneltest.Seed(tb, f, kernel.Tasks, rows...)
}

func seedRealisticHousehold(tb testing.TB, f *kerneltest.Fixture, txnCount, taskCount int) {
	tb.Helper()
	today := f.Today()
	usd := func(c int64) money.Money { return money.New(c, "USD") }
	kerneltest.Seed(tb, f, kernel.Members,
		domain.Member{ID: "marcus", Name: "Marcus"},
		domain.Member{ID: "priya", Name: "Priya"},
	)
	old := today.AddDate(0, -6, 0)
	accts := []domain.Account{
		{ID: "checking", Name: "Joint Checking", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", BalanceAsOf: today},
		{ID: "hysa", Name: "Joint Savings", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", BalanceAsOf: old},
		{ID: "card", Name: "Rewards Card", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", BalanceAsOf: today},
		{ID: "k401", Name: "401(k)", OwnerID: "marcus", Class: domain.ClassAsset, Type: domain.TypeRetirement, Currency: "USD", BalanceAsOf: old},
		{ID: "loan", Name: "Car Loan", OwnerID: "marcus", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", BalanceAsOf: old},
	}
	kerneltest.Seed(tb, f, kernel.Accounts, accts...)
	cats := []domain.Category{
		{ID: "dining", Name: "Dining", Kind: domain.KindExpense},
		{ID: "groceries", Name: "Groceries", Kind: domain.KindExpense},
		{ID: "transport", Name: "Transport", Kind: domain.KindExpense},
		{ID: "gas", Name: "Gas", Kind: domain.KindExpense, ParentID: "transport"},
		{ID: "shopping", Name: "Shopping", Kind: domain.KindExpense},
		{ID: "subs", Name: "Subscriptions", Kind: domain.KindExpense},
		{ID: "entertain", Name: "Entertainment", Kind: domain.KindExpense},
		{ID: "travel", Name: "Travel", Kind: domain.KindExpense},
		{ID: "baby", Name: "Baby", Kind: domain.KindExpense},
		{ID: "health", Name: "Health", Kind: domain.KindExpense},
		{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
	}
	kerneltest.Seed(tb, f, kernel.Categories, cats...)
	budgets := []domain.Budget{
		{ID: "bud-dining", Name: "Dining", OwnerID: domain.GroupOwnerID, CategoryID: "dining", Period: domain.PeriodMonthly, Limit: usd(30000)},
		{ID: "bud-groceries", Name: "Groceries", OwnerID: domain.GroupOwnerID, CategoryID: "groceries", Period: domain.PeriodMonthly, Limit: usd(45000), Rollover: true, RolloverStart: today.AddDate(0, -12, 0)},
		{ID: "bud-transport", Name: "Transport", OwnerID: domain.GroupOwnerID, CategoryID: "transport", Period: domain.PeriodMonthly, Limit: usd(130000)},
		{ID: "bud-baby", Name: "Baby", OwnerID: domain.GroupOwnerID, CategoryID: "baby", Period: domain.PeriodMonthly, Limit: usd(40000)},
		{ID: "bud-shopping", Name: "Shopping", OwnerID: "marcus", CategoryID: "shopping", Period: domain.PeriodMonthly, Limit: usd(20000)},
		{ID: "bud-subs", Name: "Subscriptions", OwnerID: domain.GroupOwnerID, CategoryID: "subs", Period: domain.PeriodMonthly, Limit: usd(4000)},
		{ID: "bud-health", Name: "Health", OwnerID: domain.GroupOwnerID, CategoryID: "health", Period: domain.PeriodMonthly, Limit: usd(6000)},
		{ID: "bud-fun", Name: "Entertainment", OwnerID: "marcus", CategoryID: "entertain", Period: domain.PeriodWeekly, Limit: usd(2500)},
		{ID: "bud-travel", Name: "Travel", OwnerID: domain.GroupOwnerID, CategoryID: "travel", Period: domain.PeriodQuarterly, Limit: usd(60000)},
		{ID: "bud-splurges", Name: "Splurges", OwnerID: domain.GroupOwnerID, TrackedTags: []string{"splurge", "vacation"}, Period: domain.PeriodYearly, Limit: usd(600000)},
	}
	kerneltest.Seed(tb, f, kernel.Budgets, budgets...)
	kerneltest.Seed(tb, f, kernel.Goals,
		domain.Goal{ID: "goal-house", Name: "House", TargetAmount: usd(8000000), AccountID: "hysa"},
		domain.Goal{ID: "goal-baby", Name: "Baby fund", TargetAmount: usd(1200000), AccountID: "hysa"},
	)
	kerneltest.Seed(tb, f, kernel.Recurring,
		domain.Recurring{ID: "rec-subs", Label: "Streaming", Amount: usd(-3800), Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, 5), AccountID: "checking", CategoryID: "subs"},
		domain.Recurring{ID: "rec-gym", Label: "Gym", Amount: usd(-5000), Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, -2), AccountID: "checking", CategoryID: "health"},
	)
	rng := rand.New(rand.NewPCG(361, 361))
	expCats := []string{"dining", "groceries", "gas", "shopping", "subs", "entertain", "travel", "baby", "health"}
	txns := make([]domain.Transaction, 0, txnCount)
	for i := range txnCount {
		cat := expCats[rng.IntN(len(expCats))]
		if i%30 == 0 {
			cat = "" // uncategorized -> triggers review queue
		}
		var tags []string
		if i%25 == 0 {
			tags = []string{"splurge"}
		}
		txns = append(txns, domain.Transaction{
			ID:         fmt.Sprintf("tx-%05d", i),
			AccountID:  "checking",
			Date:       today.AddDate(0, 0, -rng.IntN(3650)),
			Payee:      fmt.Sprintf("Merchant %d", i%80),
			CategoryID: cat,
			Amount:     usd(-int64(500 + rng.IntN(25000))),
			Cleared:    true,
			Tags:       tags,
		})
	}
	kerneltest.Seed(tb, f, kernel.Transactions, txns...)

	priorities := []domain.TaskPriority{domain.PriorityHigh, domain.PriorityMedium, domain.PriorityLow}
	rows := make([]domain.Task, taskCount)
	for i := range taskCount {
		status := domain.StatusOpen
		var doneAt time.Time
		if i%5 < 2 {
			status = domain.StatusDone
			doneAt = today.AddDate(0, 0, -(i % 90))
		}
		tRow := domain.Task{
			ID:       fmt.Sprintf("t%04d", i),
			Title:    fmt.Sprintf("Task %d", i+1),
			Status:   status,
			Priority: priorities[i%len(priorities)],
			Due:      today.AddDate(0, 0, (i%90)-30),
			DoneAt:   doneAt,
			MemberID: "marcus",
		}
		switch i % 8 {
		case 0:
			tRow.RelatedType, tRow.RelatedID = domain.RelatedAccount, "checking"
		case 1:
			tRow.RelatedType, tRow.RelatedID = domain.RelatedBudget, "bud-dining"
		case 2:
			tRow.RelatedType, tRow.RelatedID = domain.RelatedGoal, "goal-house"
		case 3:
			tRow.RelatedType, tRow.RelatedID = domain.RelatedTransaction, fmt.Sprintf("tx-%05d", i%txnCount)
		}
		rows[i] = tRow
	}
	kerneltest.Seed(tb, f, kernel.Tasks, rows...)
}

func BenchmarkTasksPage(b *testing.B) {
	for _, tc := range []struct {
		name  string
		txns  int
		tasks int
		view  tasks.View
	}{
		{"sample_list_3000txns", 3000, 45, tasks.View{Group: tasks.ByDay}},
		{"2000tasks_list", 3000, 2000, tasks.View{Group: tasks.ByDay}},
		{"2000tasks_board", 3000, 2000, tasks.View{Layout: tasks.Board, Group: tasks.ByLevel}},
		{"2000tasks_calendar", 3000, 2000, tasks.View{Layout: tasks.Calendar}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			f := kerneltest.New(b, func(c *kernel.Config) { c.VerifyReads = false })
			seedRealisticHousehold(b, f, tc.txns, tc.tasks)
			api := tasks.New(f.Kernel)
			if _, err := api.Page(b.Context(), tc.view); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if _, err := api.Page(b.Context(), tc.view); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkTasksSuggestions3000Txns(b *testing.B) {
	b.Run("warm_kernel", func(b *testing.B) {
		f := kerneltest.New(b, func(c *kernel.Config) { c.VerifyReads = false })
		seedRealisticHousehold(b, f, 3000, 45)
		api := tasks.New(f.Kernel)
		if _, err := api.Suggestions(b.Context()); err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			if _, err := api.Suggestions(b.Context()); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("cold_derived", func(b *testing.B) {
		f := kerneltest.New(b, func(c *kernel.Config) { c.VerifyReads = false })
		seedRealisticHousehold(b, f, 3000, 45)
		api := tasks.New(f.Kernel)
		// Warm the storage table cache once; only derived computation is measured on a fresh kernel per iter?
		// Better: measure on a fresh kernel sharing the same store so table reads + computation match first visit.
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			k, err := kernel.New(kernel.Config{Storage: f.Store, Clock: f.Clock, Identity: f.Identity})
			if err != nil {
				b.Fatal(err)
			}
			_ = api
			if _, err := tasks.New(k).Suggestions(b.Context()); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkTasksOpen(b *testing.B) {
	for _, n := range []int{45, 2000} {
		b.Run(fmt.Sprintf("%dtasks", n), func(b *testing.B) {
			f := kerneltest.New(b, func(c *kernel.Config) { c.VerifyReads = false })
			seedRealisticHousehold(b, f, 3000, n)
			api := tasks.New(f.Kernel)
			if _, err := api.Open(b.Context(), "t0000"); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if _, err := api.Open(b.Context(), "t0000"); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestTwoThousandTasksAllViews(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	seedManyTasks(t, f, 2000)
	api := tasks.New(f.Kernel)
	for _, layout := range []tasks.Layout{tasks.List, tasks.Board, tasks.Calendar} {
		page, err := api.Page(t.Context(), tasks.View{Layout: layout, PageSize: 50, Done: 20})
		if err != nil {
			t.Fatalf("layout %q: %v", layout, err)
		}
		if page.Counts.Total != 2000 || page.Counts.Done != 800 || page.Counts.Open != 1200 {
			t.Fatalf("layout %q: got counts %+v, want total=2000 done=800 open=1200", layout, page.Counts)
		}
	}
}
