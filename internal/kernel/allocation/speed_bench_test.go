// SPDX-License-Identifier: MIT

package allocation_test

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func seedAllocateBenchHousehold(tb testing.TB, txnCount int) *kerneltest.Fixture {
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
	kerneltest.Seed(tb, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: u(9000_00), BalanceAsOf: now.AddDate(0, 0, -5)},
		domain.Account{ID: "sav", Name: "HYSA", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: u(12000_00), APY: 4.5, BalanceAsOf: now.AddDate(0, 0, -5)},
		domain.Account{ID: "brok", Name: "Brokerage", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeInvestment, Currency: "USD", OpeningBalance: u(25000_00), ExpectedReturnAPR: 7.0, BalanceAsOf: now.AddDate(0, 0, -10)},
		domain.Account{ID: "card1", Name: "Visa", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: u(-2400_00), MinPayment: u(80_00), CreditLimit: u(10000_00), InterestRateAPR: domain.APR(22.99), DueDayOfMonth: 20, BalanceAsOf: now.AddDate(0, 0, -3)},
		domain.Account{ID: "loan1", Name: "Car loan", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: u(-14000_00), MinPayment: u(380_00), InterestRateAPR: domain.APR(6.5), DueDayOfMonth: 10, OriginationDate: time.Date(2024, 1, 10, 0, 0, 0, 0, time.UTC), BalanceAsOf: now.AddDate(0, 0, -5)},
		domain.Account{ID: "arch", Name: "Closed", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: u(0), Archived: true},
	)
	kerneltest.Seed(tb, f, kernel.Goals,
		domain.Goal{ID: "g-ef", Name: "Emergency fund", OwnerID: domain.GroupOwnerID, AccountID: "sav", TargetAmount: u(18000_00), CurrentAmount: u(12000_00), EssentialBasisMinor: 4000_00, Priority: 1},
		domain.Goal{ID: "g-home", Name: "House down payment", OwnerID: domain.GroupOwnerID, AccountID: "sav", TargetAmount: u(60000_00), CurrentAmount: u(4000_00), TargetDate: time.Date(2029, 6, 1, 0, 0, 0, 0, time.UTC), Priority: 2},
		domain.Goal{ID: "g-trip", Name: "Summer trip", OwnerID: domain.GroupOwnerID, TargetAmount: u(3500_00), CurrentAmount: u(800_00), TargetDate: time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC), Priority: 3},
	)
	kerneltest.Seed(tb, f, kernel.Recurring,
		domain.Recurring{ID: "r-rent", Label: "Rent", AccountID: "chk", Amount: u(-1800_00), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)},
		domain.Recurring{ID: "r-net", Label: "Internet", AccountID: "chk", Amount: u(-65_00), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)},
	)
	rng := rand.New(rand.NewPCG(361, 361))
	today := dateutil.CalendarDayUTC(now)
	days := dateutil.DaysBetween(today.AddDate(-10, 0, 0), today)
	accts := []string{"chk", "chk", "card1"}
	txns := make([]domain.Transaction, 0, txnCount+130)
	for m := -120; m <= 0; m++ {
		d := dateutil.AddMonths(dateutil.MonthStart(today), m)
		if !d.After(today) {
			txns = append(txns, domain.Transaction{
				ID: fmt.Sprintf("pay-%03d", m+120), AccountID: "chk", Date: d, Payee: "Employer", Amount: u(6000_00), Cleared: true,
			})
		}
	}
	for i := 0; len(txns) < txnCount; i++ {
		acct := accts[rng.IntN(len(accts))]
		d := today.AddDate(0, 0, -rng.IntN(days))
		amt := -int64(800 + rng.IntN(12000))
		if acct == "card1" && i%3 == 0 {
			amt = -amt
		}
		txns = append(txns, domain.Transaction{
			ID: fmt.Sprintf("t-%05d", i), AccountID: acct, Date: d, Payee: fmt.Sprintf("Shop %d", i%40), Amount: u(amt), Cleared: true,
		})
	}
	kerneltest.Seed(tb, f, kernel.Transactions, txns...)
	return f
}

func BenchmarkAllocateOpen3000(b *testing.B) {
	f := seedAllocateBenchHousehold(b, 3000)
	fresh := func(b *testing.B) allocation.API {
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
		return allocation.New(k)
	}
	b.Run("plan_cold", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			api := fresh(b)
			if _, err := api.Plan(b.Context(), allocation.Ask{UseAvailable: true}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("plan_warm_amount", func(b *testing.B) {
		api := fresh(b)
		if _, err := api.Plan(b.Context(), allocation.Ask{UseAvailable: true}); err != nil {
			b.Fatal(err)
		}
		amt := money.New(1500_00, "USD")
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			if _, err := api.Plan(b.Context(), allocation.Ask{FromAccountID: "chk", Amount: &amt}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("sources_and_plan", func(b *testing.B) {
		api := fresh(b)
		amt := money.New(1500_00, "USD")
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			if _, err := api.Sources(b.Context(), ""); err != nil {
				b.Fatal(err)
			}
			if _, err := api.Plan(b.Context(), allocation.Ask{FromAccountID: "chk", Amount: &amt}); err != nil {
				b.Fatal(err)
			}
		}
	})
}
