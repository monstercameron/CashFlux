// SPDX-License-Identifier: MIT

package investments_test

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// A holding with numbers that no form takes comes from a file that somebody changed. The page shows all others,
// names this one and leaves it out of every total and share. It can be deleted, and nothing else.
func TestAHoldingWithImpossibleNumbersIsNamedAndLeftOut(t *testing.T) {
	changes := map[string]func(*domain.Holding){
		"shares below zero":      func(h *domain.Holding) { h.Shares = -3 },
		"a price below zero":     func(h *domain.Holding) { h.CurrentPriceMinorPerShare = -100 },
		"more shares than fit":   func(h *domain.Holding) { h.Shares = 1e15 },
		"no number that is kept": func(h *domain.Holding) { h.Shares = 1e300 },
		"worth more than fits":   func(h *domain.Holding) { h.Shares, h.CurrentPriceMinorPerShare = 1e9, 1e9 },
		"a purchase like that":   func(h *domain.Holding) { h.Lots = []domain.Lot{{ID: "l", Date: on(2026, 1, 2), Shares: 1e15}} },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			f, api := empty(t)
			wrong := holding("wrong", "broker", 5, 50_00, 12_00)
			change(&wrong)
			kerneltest.Seed(t, f, kernel.Accounts, account("broker", domain.TypeInvestment, usd(1000_00), on(2026, 1, 1)))
			kerneltest.Seed(t, f, kernel.Holdings, holding("good", "broker", 10, 400_00, 50_00), wrong)

			got := page(t, api, investments.View{Months: 12})
			if len(got.Wrong) != 1 || got.Wrong[0] != (investments.Choice{ID: "wrong", Name: "Fund wrong"}) {
				t.Errorf("named: %+v", got.Wrong)
			}
			if o := got.Opening; o.Worth.Amount != usd(1000_00) || o.Gain.Amount != usd(100_00) || o.Unknown != 1 {
				t.Errorf("worth %v, gained %v, %d not known", o.Worth.Amount, o.Gain.Amount, o.Unknown)
			}
			account := got.Accounts[0]
			if account.Cash == nil || *account.Cash != usd(500_00) || account.CashNoValue != 1 {
				t.Errorf("not invested: %v without %d", account.Cash, account.CashNoValue)
			}
			if row := account.Rows[1]; !row.Wrong || row.Shares != 0 || row.Value != nil || row.Price != nil || row.Cost != nil {
				t.Errorf("its row: %+v", row)
			}
			if one, err := api.Holding(t.Context(), "wrong"); err != nil || !one.Wrong {
				t.Errorf("opened: %+v, %v", one.Row, err)
			}
			if prices, err := api.Prices(t.Context()); err != nil || len(prices.Rows) != 1 {
				t.Errorf("prices: %+v, %v", prices.Rows, err)
			}
			before := kerneltest.All(t, f, kernel.Holdings)
			_, err := api.Buy(t.Context(), investments.Purchase{ID: "more", HoldingID: "wrong", Day: today, Shares: 100_000_000, Paid: usd(1_00)})
			refuses(t, err, "shares wrong")
			receipt, err := api.Remove(t.Context(), "wrong")
			if err != nil {
				t.Fatal(err)
			}
			if after := page(t, api, investments.View{Months: 12}); len(after.Wrong) != 0 || after.Opening.Unknown != 0 {
				t.Errorf("after it is deleted: %+v", after.Wrong)
			}
			if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(kerneltest.All(t, f, kernel.Holdings), before) {
				t.Errorf("Undo does not lead back: %v", err)
			}
		})
	}
}

// A sale keeps its amounts when only its number of shares cannot be right.
func TestASaleWithImpossibleSharesIsShown(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Accounts, account("broker", domain.TypeInvestment, usd(1000_00), on(2026, 1, 1)))
	for id, shares := range map[string]float64{"many": 1e15, "below": -2, "good": 2} {
		kerneltest.Seed(t, f, kernel.RealizedSales, domain.RealizedSale{ID: id, AccountID: "broker", Name: id, Date: on(2026, 2, 1), Shares: shares, ProceedsMinor: 70_00, BasisMinor: 50_00, GainMinor: 20_00})
	}
	year := page(t, api, investments.View{Months: 12}).Sales[0]
	if len(year.Rows) != 3 || year.Gain.Amount != usd(60_00) {
		t.Fatalf("%d sales, gained %v", len(year.Rows), year.Gain.Amount)
	}
	for _, row := range year.Rows {
		if row.Wrong != (row.Name != "good") || row.Wrong && row.Shares != 0 {
			t.Errorf("%s: %+v", row.Name, row)
		}
	}
}
