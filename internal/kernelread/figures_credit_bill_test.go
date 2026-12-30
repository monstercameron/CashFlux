// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// A bill in another currency that somebody linked to a card stands for its payment only when it is as much, by
// the exchange rate. The formulas and the Credit page say the same.
func TestASmallBillInAnotherCurrencyPaysNoCard(t *testing.T) {
	on := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	usd := func(c int64) money.Money { return money.New(c, "USD") }
	for _, c := range []struct {
		euros       int64
		paid, score int
	}{{500, 0, 0}, {50_00, 3, 100}} {
		f := kerneltest.New(t)
		f.Clock.Set(on(time.July, 10).Add(12 * time.Hour))
		if _, err := f.Do(t.Context(), kernel.Command{Name: "test.rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.1})})
		}}); err != nil {
			t.Fatal(err)
		}
		kerneltest.Seed(t, f, kernel.Accounts,
			domain.Account{ID: "card", Name: "Rewards Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
				OpeningBalance: usd(-500_00), CreditLimit: usd(5000_00), DueDayOfMonth: 15, MinPayment: usd(50_00)},
			domain.Account{ID: "euros", Name: "Euros", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR", OpeningBalance: money.New(5000_00, "EUR")})
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
			ID: "bill", Label: "Card fee", AccountID: "euros", PaysAccountID: "card", Amount: money.New(-c.euros, "EUR"),
			Cadence: domain.CadenceMonthly, NextDue: on(time.January, 15),
		})
		paid := `"recurring:bill|2026-04-15":1,"recurring:bill|2026-05-15":1,"recurring:bill|2026-06-15":1`
		f.Store.Write(t, "appkv", bills.PaidKey, "{"+paid+"}")

		page, err := credit.New(f.Kernel).Page(t.Context(), credit.View{})
		if err != nil {
			t.Fatal(err)
		}
		if page.Payments.Paid != c.paid || page.Payments.Judged < 3 {
			t.Errorf("a bill of %d euro cents: the Credit page says %d of %d", c.euros, page.Payments.Paid, page.Payments.Judged)
		}
		h := read(t, f, func(r kernel.Reader) (*figures.Household, error) {
			return kernelread.Figures(r, figures.MonthOf(on(time.July, 10)), "")
		})
		if score, err := h.Value("credit_ontime_score"); err != nil || score.String() != fmt.Sprint(c.score) {
			t.Errorf("a bill of %d euro cents: credit_ontime_score is %v, %v, want %d", c.euros, score, err, c.score)
		}
	}
}
