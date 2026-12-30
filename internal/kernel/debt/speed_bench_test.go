// SPDX-License-Identifier: MIT

package debt_test

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func seedDebtBenchHousehold(tb testing.TB, txnCount int, highCardDebt bool) *kerneltest.Fixture {
	tb.Helper()
	f := kerneltest.New(tb, func(c *kernel.Config) { c.VerifyReads = false; c.Reactions = nil })
	now := time.Date(2026, time.July, 15, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(now)
	if _, err := f.Do(tb.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{
			BaseCurrency: "USD",
			FXRates:      currency.Quotes(map[string]float64{"EUR": 1.1}),
		})
	}}); err != nil {
		tb.Fatal(err)
	}
	u := func(minor int64) money.Money { return money.New(minor, "USD") }
	cardOpen := u(-3800_00)
	if highCardDebt {
		cardOpen = u(-55000_00) // triggers non-clearing minimum plan -> b.needed() binary search
	}
	kerneltest.Seed(tb, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: u(6500_00), BalanceAsOf: now.AddDate(0, 0, -5)},
		domain.Account{ID: "mortgage", Name: "Mortgage", Class: domain.ClassLiability, Type: domain.TypeMortgage, Currency: "USD", OpeningBalance: u(-244000_00), InterestRateAPR: domain.APR(4.1), DueDayOfMonth: 1, MinPayment: u(1480_00), TermMonths: 360, OriginationDate: time.Date(2019, 9, 1, 0, 0, 0, 0, time.UTC)},
		domain.Account{ID: "car-m", Name: "Marcus's Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: u(-38000_00), InterestRateAPR: domain.APR(7.4), DueDayOfMonth: 15, MinPayment: u(620_00), TermMonths: 72, OriginationDate: time.Date(2023, 3, 15, 0, 0, 0, 0, time.UTC)},
		domain.Account{ID: "car-p", Name: "Priya's Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: u(-26000_00), InterestRateAPR: domain.APR(6.9), DueDayOfMonth: 17, MinPayment: u(480_00), TermMonths: 60, OriginationDate: time.Date(2024, 1, 17, 0, 0, 0, 0, time.UTC)},
		domain.Account{ID: "family", Name: "Loan from parents", Class: domain.ClassLiability, Type: domain.TypePersonalLoan, Currency: "USD", OpeningBalance: u(-8000_00), DueDayOfMonth: 1, MinPayment: u(200_00), TermMonths: 48, OriginationDate: time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)},
		domain.Account{ID: "sloan", Name: "Student Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: u(-38000_00), InterestRateAPR: domain.APR(5.5), DueDayOfMonth: 5, MinPayment: u(320_00), TermMonths: 120, OriginationDate: time.Date(2018, 6, 5, 0, 0, 0, 0, time.UTC)},
		domain.Account{ID: "card", Name: "Rewards Credit Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: cardOpen, CreditLimit: u(15000_00), InterestRateAPR: domain.APR(24.99), DueDayOfMonth: 22, MinPayment: u(220_00)},
	)
	rng := rand.New(rand.NewPCG(361, 361))
	today := dateutil.CalendarDayUTC(now)
	days := dateutil.DaysBetween(today.AddDate(-10, 0, 0), today)
	accts := []string{"chk", "chk", "card"}
	txns := make([]domain.Transaction, 0, txnCount)
	for i := range txnCount {
		acct := accts[rng.IntN(len(accts))]
		d := today.AddDate(0, 0, -rng.IntN(days))
		amt := -int64(500 + rng.IntN(12000))
		if acct == "card" && !highCardDebt && i%2 == 0 {
			amt = -amt
		}
		txns = append(txns, domain.Transaction{
			ID: fmt.Sprintf("t-%05d", i), AccountID: acct, Date: d, Payee: fmt.Sprintf("Shop %d", i%40), Amount: u(amt), Cleared: true,
		})
	}
	kerneltest.Seed(tb, f, kernel.Transactions, txns...)
	return f
}

func BenchmarkDebtOpen3000(b *testing.B) {
	for _, tc := range []struct {
		name         string
		highCardDebt bool
	}{
		{"needed_path", true},
		{"clearing_path", false},
	} {
		b.Run(tc.name, func(b *testing.B) {
			f := seedDebtBenchHousehold(b, 3000, tc.highCardDebt)
			fresh := func(b *testing.B) debt.API {
				b.StopTimer()
				defer b.StartTimer()
				k, err := kernel.New(kernel.Config{Storage: f.Store, Clock: f.Clock, Identity: f.Identity})
				if err != nil {
					b.Fatal(err)
				}
				if _, err := kernel.Query(b.Context(), k, func(r kernel.Reader) (int, error) {
					l, err := kernel.List(r, kernel.Transactions)
					return len(l), err
				}); err != nil {
					b.Fatal(err)
				}
				return debt.New(k)
			}
			b.Run("frame_and_page_cold", func(b *testing.B) {
				b.ReportAllocs()
				for range b.N {
					api := fresh(b)
					if _, err := api.Frame(b.Context()); err != nil {
						b.Fatal(err)
					}
					if _, err := api.Page(b.Context(), debt.View{}); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("page_try_extra", func(b *testing.B) {
				api := fresh(b)
				if _, err := api.Frame(b.Context()); err != nil {
					b.Fatal(err)
				}
				if _, err := api.Page(b.Context(), debt.View{}); err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				b.ResetTimer()
				for range b.N {
					if _, err := api.Page(b.Context(), debt.View{Extra: "250"}); err != nil {
						b.Fatal(err)
					}
				}
			})
		})
	}
}
