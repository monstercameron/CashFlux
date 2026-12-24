// SPDX-License-Identifier: MIT

package budgets_test

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestBudgetsPageEveryMethodZeroBasedFirst(t *testing.T) {
	f, api := lived(t)
	change(t, f, func(s *settings.Settings) { s.FlexBudget = 90000 })
	methods := []budgets.Method{budgets.ZeroBased, budgets.Simple, budgets.Envelope, budgets.Flex}
	for _, method := range methods {
		t.Run(string(method), func(t *testing.T) {
			if _, err := api.SetMethod(t.Context(), method); err != nil {
				t.Fatal(err)
			}
			view := monthView(time.March, "")
			first := page(t, api, view)
			second := page(t, api, view)
			if !reflect.DeepEqual(first, second) {
				t.Fatalf("method %s: warm page differs from cold page", method)
			}
			// Fresh kernel without cache must match identically.
			k2, err := kernel.New(kernel.Config{Storage: f.Store, Clock: f.Clock, Identity: f.Identity, VerifyReads: false})
			if err != nil {
				t.Fatal(err)
			}
			cold := page(t, budgets.New(k2), view)
			if !reflect.DeepEqual(first, cold) {
				t.Fatalf("method %s: cached page differs from fresh kernel page", method)
			}
		})
	}
}

func BenchmarkBudgetsPage50k(b *testing.B) {
	f := kerneltest.New(b, func(c *kernel.Config) { c.VerifyReads = false })
	f.Store.Write(b, "settings", "app", settings.Settings{BaseCurrency: "USD", BudgetMethodology: string(budgets.ZeroBased), FlexBudget: 2500_00})
	today := f.Today()
	kerneltest.Seed(b, f, kernel.Accounts, domain.Account{
		ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OwnerID: domain.GroupOwnerID, OpeningBalance: usd(100_000_00),
	})
	for i := range 15 {
		cat := fmt.Sprintf("cat-%02d", i)
		kerneltest.Seed(b, f, kernel.Categories, domain.Category{ID: cat, Name: fmt.Sprintf("Category %02d", i), Kind: domain.KindExpense})
		kerneltest.Seed(b, f, kernel.Budgets, domain.Budget{
			ID: fmt.Sprintf("b-%02d", i), Name: fmt.Sprintf("Budget %02d", i),
			CategoryID: cat, Period: domain.PeriodMonthly, Scope: domain.ScopeShared, Limit: usd(500_00),
		})
	}
	kerneltest.Seed(b, f, kernel.Categories, domain.Category{ID: "pay", Name: "Pay", Kind: domain.KindIncome})
	txns := make([]domain.Transaction, 50_000)
	for i := range txns {
		cat := fmt.Sprintf("cat-%02d", i%15)
		amt := usd(-int64(500 + i%3000))
		if i%25 == 0 {
			cat, amt = "pay", usd(2500_00)
		}
		txns[i] = domain.Transaction{
			ID: fmt.Sprintf("t%05d", i), AccountID: "chk", CategoryID: cat,
			Date: today.AddDate(0, 0, -(i % 3650)), Payee: "Shop", Desc: "Item",
			Amount: amt, Source: domain.TxnSourceManual,
		}
	}
	kerneltest.Seed(b, f, kernel.Transactions, txns...)
	api := budgets.New(f.Kernel)
	view := budgets.View{From: time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC), To: today}
	if _, err := api.Page(b.Context(), view); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := api.Page(b.Context(), view); err != nil {
			b.Fatal(err)
		}
	}
}
