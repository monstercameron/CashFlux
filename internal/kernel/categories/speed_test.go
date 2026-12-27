// SPDX-License-Identifier: MIT

package categories_test

import (
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestCategories500Scale(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	acct := domain.Account{ID: "a1", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	kerneltest.Seed(t, f, kernel.Accounts, acct)

	cats := make([]domain.Category, 500)
	for i := range cats {
		parent := ""
		if i >= 50 {
			parent = fmt.Sprintf("c%03d", i%50)
		}
		kind := domain.KindExpense
		if i%10 == 0 && i < 50 {
			kind = domain.KindIncome
		}
		cats[i] = domain.Category{ID: fmt.Sprintf("c%03d", i), Name: fmt.Sprintf("Cat %03d", i), Kind: kind, ParentID: parent}
	}
	kerneltest.Seed(t, f, kernel.Categories, cats...)

	txns := make([]domain.Transaction, 2000)
	for i := range txns {
		cat := cats[i%len(cats)]
		amt := -int64(100 + i%5000)
		if cat.Kind == domain.KindIncome {
			amt = -amt
		}
		txns[i] = domain.Transaction{
			ID:         fmt.Sprintf("t%04d", i),
			AccountID:  acct.ID,
			CategoryID: cat.ID,
			Date:       f.Today().AddDate(0, 0, -(i % 300)),
			Amount:     money.New(amt, "USD"),
		}
	}
	kerneltest.Seed(t, f, kernel.Transactions, txns...)

	api := categories.New(f.Kernel)
	page, err := api.Page(t.Context(), categories.View{})
	if err != nil {
		t.Fatal(err)
	}
	if page.Count != 500 {
		t.Fatalf("Count = %d, want 500", page.Count)
	}
}
