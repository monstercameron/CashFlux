// SPDX-License-Identifier: MIT

package transactions

import (
	"fmt"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestWaitingReusesWarmPayeeCacheAndMatchesCold(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	now := time.Date(2026, time.April, 15, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(now)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
	)
	// Seed 600 imported bank-formatted payees (which trigger payeeclean regexes when uncached)
	// plus unsettled transactions so transactions.waiting triggers habitsOf.
	txns := make([]domain.Transaction, 0, 620)
	for i := range 600 {
		raw := fmt.Sprintf("SQ *LOCAL COFFEE #%04d SAN FRANCISCO CA", i%200)
		cat := "food"
		if i%60 == 0 {
			cat = ""
		}
		txns = append(txns, domain.Transaction{
			ID:         fmt.Sprintf("w-%04d", i),
			AccountID:  "chk",
			CategoryID: cat,
			Payee:      raw,
			Desc:       raw,
			Date:       now.AddDate(0, 0, -(i % 180)),
			Amount:     money.New(-550, "USD"),
			Source:     domain.TxnSourceImported,
			Reviewed:   cat != "",
		})
	}
	kerneltest.Seed(t, f, kernel.Transactions, txns...)

	run := func(warmPayees bool) (Concern, uint64) {
		k, err := kernel.New(kernel.Config{Storage: f.Store, Clock: f.Clock, Identity: f.Identity, VerifyReads: false})
		if err != nil {
			t.Fatal(err)
		}
		var got Concern
		var allocs uint64
		if _, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (int, error) {
			b, err := readBooks(r, now)
			if err != nil {
				return 0, err
			}
			if _, err := b.unlinked(); err != nil {
				return 0, err
			}
			if _, err := b.twice(); err != nil {
				return 0, err
			}
			if warmPayees {
				// Pre-warm b.shown / b.lower as spentAt does during Page.
				if _, err := b.paidBook(); err != nil {
					return 0, err
				}
			}
			flt, err := b.filterOf(View{Time: Time{Kind: ThisMonth}})
			if err != nil {
				return 0, err
			}
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			concerns, err := flt.concerns(nil, nil)
			runtime.ReadMemStats(&after)
			if err != nil {
				return 0, err
			}
			allocs = after.Mallocs - before.Mallocs
			for _, c := range concerns {
				if c.Kind == ConcernWaiting {
					got = c
				}
			}
			return 0, nil
		}); err != nil {
			t.Fatal(err)
		}
		return got, allocs
	}

	coldConcern, coldAllocs := run(false)
	warmConcern, warmAllocs := run(true)
	if !reflect.DeepEqual(warmConcern, coldConcern) {
		t.Fatalf("waiting concern mismatch: warm=%+v cold=%+v", warmConcern, coldConcern)
	}
	if warmConcern.Count == 0 {
		t.Fatal("expected unsettled transactions in ConcernWaiting")
	}
	t.Logf("cold transactions.waiting allocs: withoutWarmPayees=%d withWarmPayees=%d", coldAllocs, warmAllocs)
	// Sharing b.shown/b.lower into transactions.waiting skips running the payeeclean regexes again. That saves
	// at least two allocations for each of the 200 different payees. The rest of the work is the same both times
	// and grows when coverage is measured, so the test looks at what is saved and not at the ratio.
	if warmAllocs+2*200 > coldAllocs {
		t.Fatalf("warm payee cache did not cut cold waiting allocs enough: withWarmPayees=%d withoutWarmPayees=%d", warmAllocs, coldAllocs)
	}
}
