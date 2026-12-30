// SPDX-License-Identifier: MIT

package recurring_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
)

func seedRecurringBench(b *testing.B, txnCount int) *kerneltest.Fixture {
	b.Helper()
	f := kerneltest.New(b, func(c *kernel.Config) { c.VerifyReads = false })
	today := f.Today()
	usd := func(c int64) money.Money { return money.New(c, "USD") }
	kerneltest.Seed(b, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(4200_00)},
		domain.Account{ID: "card", Name: "Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OpeningBalance: usd(-612_40), MinPayment: usd(35_00), DueDayOfMonth: 5},
	)
	kerneltest.Seed(b, f, kernel.Categories, domain.Category{ID: "subs", Name: "Subscriptions", Kind: domain.KindExpense})
	kerneltest.Seed(b, f, kernel.Recurring,
		domain.Recurring{ID: "power", Label: "City Power", Amount: usd(-96_00), Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, -4), AccountID: "checking"},
		domain.Recurring{ID: "phone", Label: "Phone", Amount: usd(-45_00), Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, 1), AccountID: "checking", Autopay: true},
		domain.Recurring{ID: "netflix", Label: "Netflix", Amount: usd(-17_99), Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, 5), AccountID: "checking", CategoryID: "subs"},
		domain.Recurring{ID: "rent", Label: "Rent", Amount: usd(-1400_00), Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, 14), AccountID: "checking"},
		domain.Recurring{ID: "pay", Label: "Paycheck", Amount: usd(2150_00), Cadence: domain.CadenceBiweekly, NextDue: today.AddDate(0, 0, 9), AccountID: "checking"},
	)
	all := make([]domain.Transaction, txnCount)
	for i := range all {
		payee := fmt.Sprintf("Shop %d", i%60)
		all[i] = domain.Transaction{
			ID: fmt.Sprintf("rtx-%05d", i), AccountID: "checking", Date: today.AddDate(0, 0, -(i * 6 / 5)),
			Payee: payee, Desc: payee, Amount: usd(-int64(500 + (i%50)*100)), CategoryID: "subs", Cleared: true,
		}
	}
	kerneltest.Seed(b, f, kernel.Transactions, all...)
	return f
}

func BenchmarkRecurringOpen3000(b *testing.B) {
	f := seedRecurringBench(b, 3000)
	fresh := func(b *testing.B) recurring.API {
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
		return recurring.New(k)
	}
	view := recurring.View{SkipReview: true, SkipGroups: true, SkipAgenda: true}
	b.Run("page/first", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if _, err := fresh(b).Page(b.Context(), view); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("review/first", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if _, err := fresh(b).Review(b.Context()); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("choices/again", func(b *testing.B) {
		api := fresh(b)
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			if _, err := api.Choices(b.Context()); err != nil {
				b.Fatal(err)
			}
		}
	})
	_ = time.UTC
}
