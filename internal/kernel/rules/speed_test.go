// SPDX-License-Identifier: MIT

package rules_test

import (
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/money"
	rulemodel "github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func BenchmarkRules500x50000(b *testing.B) {
	f := kerneltest.New(b, func(c *kernel.Config) { c.VerifyReads = false })
	f.Store.Write(b, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	acct := domain.Account{ID: "a1", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	cat := domain.Category{ID: "c1", Name: "Food", Kind: domain.KindExpense}
	kerneltest.Seed(b, f, kernel.Accounts, acct)
	kerneltest.Seed(b, f, kernel.Categories, cat)

	rs := make([]rulemodel.Rule, 500)
	for i := range rs {
		rs[i] = rulemodel.Rule{
			ID:            fmt.Sprintf("r%03d", i),
			Order:         i,
			Match:         fmt.Sprintf("merchant-%03d", i),
			SetCategoryID: cat.ID,
		}
	}
	kerneltest.Seed(b, f, kernel.Rules, rs...)

	txns := make([]domain.Transaction, 50000)
	for i := range txns {
		txns[i] = domain.Transaction{
			ID:        fmt.Sprintf("t%05d", i),
			AccountID: acct.ID,
			Payee:     fmt.Sprintf("merchant-%03d store", i%600),
			Date:      f.Today().AddDate(0, 0, -(i % 700)),
			Amount:    money.New(-int64(100+i%5000), "USD"),
		}
	}
	kerneltest.Seed(b, f, kernel.Transactions, txns...)

	api := rules.New(f.Kernel)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := api.Page(b.Context(), rules.View{}); err != nil {
			b.Fatal(err)
		}
	}
}
