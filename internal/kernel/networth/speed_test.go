// SPDX-License-Identifier: MIT

package networth_test

import (
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestTenYearHistorySharedAcrossViews(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(100000, "USD")},
		domain.Account{ID: "inv", Name: "Invested", Class: domain.ClassAsset, Type: domain.TypeInvestment, Currency: "USD", OpeningBalance: money.New(500000, "USD")},
	)
	today := f.Today()
	txns := make([]domain.Transaction, 3000)
	for i := range txns {
		acct := "chk"
		if i%3 == 0 {
			acct = "inv"
		}
		amt := money.New(-int64(1000+(i%5000)), "USD")
		if i%10 == 0 {
			amt = money.New(25000, "USD")
		}
		txns[i] = domain.Transaction{
			ID: fmt.Sprintf("tx%05d", i), AccountID: acct, Date: today.AddDate(0, 0, -(i % 3650)),
			Payee: "Shop", Desc: "Shop", Amount: amt, Cleared: true, Source: domain.TxnSourceManual,
		}
	}
	kerneltest.Seed(t, f, kernel.Transactions, txns...)

	api := networth.New(f.Kernel)
	page, err := api.Page(t.Context(), networth.View{Months: networth.AllTime})
	if err != nil {
		t.Fatalf("networth.Page(AllTime): %v", err)
	}
	if len(page.Points) == 0 {
		t.Fatal("expected non-empty history points")
	}
	last := page.Points[len(page.Points)-1]
	if last.Net != page.Net.Amount {
		t.Fatalf("last chart point net %v != page net %v", last.Net, page.Net.Amount)
	}
	if want := page.Own.Total.Amount.Amount - page.Owe.Total.Amount.Amount; want != page.Net.Amount.Amount {
		t.Fatalf("balance sheet own-owe %d != page net %d", want, page.Net.Amount.Amount)
	}
}
