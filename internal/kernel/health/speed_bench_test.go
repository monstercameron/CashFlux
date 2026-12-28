// SPDX-License-Identifier: MIT

package health_test

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func seedHealthBenchHousehold(tb testing.TB, txnCount int) (*kerneltest.Fixture, time.Time) {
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
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: u(6500_00), BalanceAsOf: now.AddDate(0, 0, -5)},
		domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: u(14000_00), BalanceAsOf: now.AddDate(0, 0, -5)},
		domain.Account{ID: "card1", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: u(-1800_00), MinPayment: u(65_00), CreditLimit: u(8000_00), InterestRateAPR: domain.APR(21.99), DueDayOfMonth: 15, BalanceAsOf: now.AddDate(0, 0, -3)},
		domain.Account{ID: "card2", Name: "Amex", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: u(-450_00), MinPayment: u(35_00), CreditLimit: u(5000_00), InterestRateAPR: domain.APR(19.49), DueDayOfMonth: 22, BalanceAsOf: now.AddDate(0, 0, -3)},
		domain.Account{ID: "auto", Name: "Car loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: u(-18500_00), MinPayment: u(420_00), InterestRateAPR: domain.APR(6.5), DueDayOfMonth: 5, OriginationDate: time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC), BalanceAsOf: now.AddDate(0, 0, -10)},
		domain.Account{ID: "arch", Name: "Old bank", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: u(0), Archived: true},
	)
	cats := []domain.Category{
		{ID: "cat-food", Name: "Food", Kind: domain.KindExpense},
		{ID: "cat-groceries", Name: "Groceries", ParentID: "cat-food", Kind: domain.KindExpense},
		{ID: "cat-dining", Name: "Dining", ParentID: "cat-food", Kind: domain.KindExpense},
		{ID: "cat-transport", Name: "Transport", Kind: domain.KindExpense},
		{ID: "cat-housing", Name: "Housing", Kind: domain.KindExpense},
		{ID: "cat-shopping", Name: "Shopping", Kind: domain.KindExpense},
		{ID: "cat-subs", Name: "Subscriptions", Kind: domain.KindExpense},
		{ID: "cat-fun", Name: "Entertainment", Kind: domain.KindExpense},
		{ID: "cat-travel", Name: "Travel", Kind: domain.KindExpense},
		{ID: "cat-income", Name: "Salary", Kind: domain.KindIncome},
	}
	kerneltest.Seed(tb, f, kernel.Categories, cats...)
	kerneltest.Seed(tb, f, kernel.Budgets,
		domain.Budget{ID: "b-dining", Name: "Dining", CategoryID: "cat-dining", Period: domain.PeriodMonthly, Limit: u(300_00)},
		domain.Budget{ID: "b-groceries", Name: "Groceries", CategoryID: "cat-groceries", Period: domain.PeriodMonthly, Limit: u(450_00), Rollover: true, RolloverStart: time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC)},
		domain.Budget{ID: "b-transport", Name: "Transport", CategoryID: "cat-transport", Period: domain.PeriodMonthly, Limit: u(500_00)},
		domain.Budget{ID: "b-shopping", Name: "Shopping", CategoryID: "cat-shopping", Period: domain.PeriodMonthly, Limit: u(250_00)},
		domain.Budget{ID: "b-subs", Name: "Subscriptions", CategoryID: "cat-subs", Period: domain.PeriodMonthly, Limit: u(80_00)},
		domain.Budget{ID: "b-fun", Name: "Entertainment", CategoryID: "cat-fun", Period: domain.PeriodWeekly, Limit: u(40_00)},
		domain.Budget{ID: "b-travel", Name: "Travel", CategoryID: "cat-travel", Period: domain.PeriodQuarterly, Limit: u(600_00)},
		domain.Budget{ID: "b-splurge", Name: "Splurges", TrackedTags: []string{"splurge", "vacation"}, Period: domain.PeriodYearly, Limit: u(3000_00)},
	)
	kerneltest.Seed(tb, f, kernel.Recurring,
		domain.Recurring{ID: "r-rent", Label: "Rent", AccountID: "chk", CategoryID: "cat-housing", Amount: u(-1800_00), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)},
		domain.Recurring{ID: "r-net", Label: "Internet", AccountID: "chk", CategoryID: "cat-subs", Amount: u(-65_00), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 7, 20, 0, 0, 0, 0, time.UTC)},
		domain.Recurring{ID: "r-stream", Label: "Streaming", AccountID: "card1", CategoryID: "cat-subs", Amount: u(-18_00), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 7, 25, 0, 0, 0, 0, time.UTC)},
		domain.Recurring{ID: "r-auto", Label: "Car payment", AccountID: "chk", CategoryID: "cat-transport", Amount: u(-420_00), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 8, 5, 0, 0, 0, 0, time.UTC)},
		domain.Recurring{ID: "r-pay", Label: "Paycheck", AccountID: "chk", CategoryID: "cat-income", Amount: u(3200_00), Cadence: domain.CadenceBiweekly, NextDue: time.Date(2026, 7, 24, 0, 0, 0, 0, time.UTC)},
	)

	rng := rand.New(rand.NewPCG(361, 361))
	today := dateutil.CalendarDayUTC(now)
	days := dateutil.DaysBetween(today.AddDate(-10, 0, 0), today)
	expenseCats := []string{"cat-groceries", "cat-dining", "cat-transport", "cat-housing", "cat-shopping", "cat-subs", "cat-fun", "cat-travel"}
	accts := []string{"chk", "card1", "card2"}
	txns := make([]domain.Transaction, 0, txnCount+240)
	// Monthly paychecks across 10 years so income/savings are realistic.
	for m := -120; m <= 0; m++ {
		d := dateutil.AddMonths(dateutil.MonthStart(today), m)
		if !d.After(today) {
			txns = append(txns, domain.Transaction{
				ID: fmt.Sprintf("pay-%03d", m+120), AccountID: "chk", Date: d, Payee: "Employer", CategoryID: "cat-income", Amount: u(5500_00), Cleared: true,
			})
		}
	}
	for i := 0; len(txns) < txnCount; i++ {
		d := today.AddDate(0, 0, -rng.IntN(days))
		cat := expenseCats[rng.IntN(len(expenseCats))]
		acct := accts[rng.IntN(len(accts))]
		amt := -int64(800 + rng.IntN(18000))
		t := domain.Transaction{
			ID: fmt.Sprintf("t-%05d", i), AccountID: acct, Date: d, Payee: fmt.Sprintf("Shop %d", i%40),
			CategoryID: cat, Amount: u(amt), Cleared: true,
		}
		if rng.IntN(25) == 0 {
			t.Tags = []string{"splurge"}
		}
		if rng.IntN(50) == 0 && len(txns)+1 < txnCount {
			t.CategoryID, t.TransferAccountID, t.TransferGroupID = "", "sav", t.ID
			other := t
			other.ID, other.AccountID, other.TransferAccountID, other.Amount = t.ID+"-to", "sav", acct, t.Amount.Neg()
			txns = append(txns, t, other)
			continue
		}
		if rng.IntN(20) == 0 {
			half := amt / 2
			t.CategoryID = "" // the parts have theirs
			t.Splits = []domain.CategorySplit{
				{CategoryID: cat, Amount: u(half)},
				{CategoryID: expenseCats[rng.IntN(len(expenseCats))], Amount: u(amt - half)},
			}
		}
		txns = append(txns, t)
	}
	kerneltest.Seed(tb, f, kernel.Transactions, txns...)
	return f, now
}

func BenchmarkHealthPage3000(b *testing.B) {
	f, _ := seedHealthBenchHousehold(b, 3000)
	fresh := func(b *testing.B) health.API {
		b.StopTimer()
		defer b.StartTimer()
		k, err := kernel.New(kernel.Config{Storage: f.Store, Clock: f.Clock, Identity: f.Identity})
		if err != nil {
			b.Fatal(err)
		}
		// Warm storage decoded cache (mirrors app open after initial load).
		if _, err := kernel.Query(b.Context(), k, func(r kernel.Reader) (int, error) {
			l, err := kernel.List(r, kernel.Transactions)
			return len(l), err
		}); err != nil {
			b.Fatal(err)
		}
		return health.New(k)
	}
	b.Run("cold_derived", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			api := fresh(b)
			if _, err := api.Page(b.Context()); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("warm_same_kernel", func(b *testing.B) {
		api := fresh(b)
		if _, err := api.Page(b.Context()); err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			if _, err := api.Page(b.Context()); err != nil {
				b.Fatal(err)
			}
		}
	})
}
