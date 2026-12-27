// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// BenchmarkOpen is what the page asks for when it opens: the list of the month and the strip of its days.
// The records are decoded already, and nothing that is worked out from them is kept.
func BenchmarkOpen(b *testing.B) {
	f, _ := household(b, func(c *kernel.Config) { c.VerifyReads = false; c.Reactions = nil })
	f.Broken("some splits miss a cent on purpose", integrity.CheckSplitSum)
	all, links := transactions.TenYears(3000)
	kerneltest.Seed(b, f, kernel.Transactions, all...)
	kerneltest.Seed(b, f, kernel.TxnLinks, links...)
	month := transactions.Time{Kind: transactions.Month, From: on(time.March, 1)}
	fresh := func(b *testing.B) transactions.API {
		b.StopTimer()
		defer b.StartTimer()
		k, err := kernel.New(kernel.Config{Storage: f.Store, Clock: f.Clock, Identity: f.Identity})
		if err != nil {
			b.Fatal(err)
		}
		if _, err := kernel.Query(b.Context(), k, func(r kernel.Reader) (int, error) { l, err := kernel.List(r, kernel.Transactions); return len(l), err }); err != nil {
			b.Fatal(err)
		}
		return transactions.New(k)
	}
	b.Run("page/first", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			page(b, fresh(b), transactions.View{Time: month, Limit: 25})
		}
	})
	b.Run("page/again", func(b *testing.B) {
		api := fresh(b)
		page(b, api, transactions.View{Time: month, Limit: 25})
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			page(b, api, transactions.View{Time: month, Limit: 25})
		}
	})
	b.Run("strip/again", func(b *testing.B) {
		api := fresh(b)
		page(b, api, transactions.View{Time: month, Limit: 25})
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			if _, err := api.Calendar(b.Context(), transactions.View{Time: month}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("read/again", func(b *testing.B) {
		api := fresh(b)
		id := page(b, api, transactions.View{Time: month, Limit: 25}).IDs[0]
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			if _, err := api.Transaction(b.Context(), id); err != nil {
				b.Fatal(err)
			}
		}
	})
}
