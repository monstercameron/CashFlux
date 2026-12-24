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

func seedRulesScale(tb testing.TB, ruleCount, txnCount int) rules.API {
	tb.Helper()
	f := kerneltest.New(tb, func(c *kernel.Config) { c.VerifyReads = false })
	f.Store.Write(tb, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	acct := domain.Account{ID: "a1", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	cat := domain.Category{ID: "c1", Name: "Food", Kind: domain.KindExpense}
	kerneltest.Seed(tb, f, kernel.Accounts, acct)
	kerneltest.Seed(tb, f, kernel.Categories, cat)

	rs := make([]rulemodel.Rule, ruleCount)
	for i := range rs {
		rs[i] = rulemodel.Rule{
			ID:            fmt.Sprintf("r%03d", i),
			Order:         i,
			Match:         fmt.Sprintf("merchant-%03d", i),
			SetCategoryID: cat.ID,
		}
	}
	kerneltest.Seed(tb, f, kernel.Rules, rs...)

	txns := make([]domain.Transaction, txnCount)
	for i := range txns {
		txns[i] = domain.Transaction{
			ID:        fmt.Sprintf("t%05d", i),
			AccountID: acct.ID,
			Payee:     fmt.Sprintf("merchant-%03d store", i%600),
			Date:      f.Today().AddDate(0, 0, -(i % 700)),
			Amount:    money.New(-int64(100+i%5000), "USD"),
		}
	}
	kerneltest.Seed(tb, f, kernel.Transactions, txns...)
	return rules.New(f.Kernel)
}

func checkRulesScale(t *testing.T, ruleCount, txnCount int) {
	t.Helper()
	api := seedRulesScale(t, ruleCount, txnCount)
	page, err := api.Page(t.Context(), rules.View{})
	if err != nil {
		t.Fatal(err)
	}
	if page.Count != ruleCount || len(page.Rules) != ruleCount {
		t.Fatalf("got Count=%d len=%d, want %d", page.Count, len(page.Rules), ruleCount)
	}
	if page.Standing.Counted == 0 || page.Standing.Covered == 0 {
		t.Fatalf("unexpected standing: %+v", page.Standing)
	}
	var sumMatched int
	for _, r := range page.Rules {
		sumMatched += r.Decided
	}
	if sumMatched != page.Standing.Covered {
		t.Errorf("sum of rule matches (%d) != standing covered (%d)", sumMatched, page.Standing.Covered)
	}
}

func TestRules500x50000(t *testing.T) {
	checkRulesScale(t, 500, 50_000)
}

func BenchmarkRules500x50000(b *testing.B) {
	api := seedRulesScale(b, 500, 50_000)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := api.Page(b.Context(), rules.View{}); err != nil {
			b.Fatal(err)
		}
	}
}
