// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package investments_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/investments"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// holds opens the page on one account that holds count funds of 2 at $50.00, whose prices have no day.
func holds(t *testing.T, count int, address string) *webuitest.Screen {
	t.Helper()
	app := webuitest.New(t)
	app.Clock.Set(time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "broker", Name: "Brokerage", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset,
		Type: domain.TypeInvestment, Currency: "USD", OpeningBalance: usd(int64(count) * 10000), BalanceAsOf: day(2026, 12, 1)})
	kerneltest.Seed(t, app.Fixture, kernel.Categories, domain.Category{ID: "div", Name: "Dividends", Kind: domain.KindIncome})
	for i := range count {
		kerneltest.Seed(t, app.Fixture, kernel.Holdings, domain.Holding{ID: fmt.Sprintf("fund-%02d", i), AccountID: "broker", Name: fmt.Sprintf("Fund number %02d", i),
			Shares: 2, CurrentPriceMinorPerShare: 5000, CostBasisMinor: 8000, AssetClass: string(investments.Stocks)})
	}
	return app.Open(t, "/investments", address, page.Page(investments.New(app.Kernel)), page.Copy)
}

func TestOneHolding(t *testing.T) {
	s := holds(t, 1, "/investments")
	sees(t, s, "Your investments are worth $100.", "Since you bought it, what you hold has gained $20.", "Fund number 00", "at $50.00", "The price needs a look because it has no date")
	hides(t, s, "nobody can say how old they are")
	s.Press("button", "Enter the fee of Fund number 00")
	s.Field("Yearly fee (%)")
}

// A long list is shortened, says by how much, and the figures count what is out of sight.
func TestManyHoldings(t *testing.T) {
	s := holds(t, 60, "/investments")
	sees(t, s, "Your investments are worth $6,000.", "Since you bought it, what you hold has gained $1,200.", "All 60 prices need a look because they have no date", "50 more")
	hides(t, s, "Fund number 59")
}

// A dividend is money that comes into the account, and needs a category.
func TestADividendRaisesTheBalance(t *testing.T) {
	s := holds(t, 1, "/investments?income=fund-00")
	s.Fill("Amount", "19.20")
	press(s, inDrawer, "Record dividend")
	sees(t, s, "This field is required.")
	s.WaitFor("the choices", func() bool {
		if len(s.QueryAll(`[role="option"]`)) > 0 {
			return true
		}
		s.User.Press(s.Field("Category"), "ArrowDown")
		return false
	})
	s.Fill("Category", "Dividends")
	s.Press("option", "Dividends")
	press(s, inDrawer, "Record dividend")
	sees(t, s, "Your investments are worth $119.", "Cash and other", "$19 in the last 12 months")
	s.Press("button", "Undo")
	sees(t, s, "Your investments are worth $100.")
}
