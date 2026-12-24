// SPDX-License-Identifier: MIT

package transactions_test

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

type countingTxnStore struct {
	kernel.Storage
	txnLists atomic.Int64
}

func (c *countingTxnStore) List(ctx context.Context, at kernel.Version, table string) ([]kernel.Record, error) {
	if table == kernel.Transactions.Table() {
		c.txnLists.Add(1)
	}
	return c.Storage.List(ctx, at, table)
}

func TestFiftyThousandTransactions(t *testing.T) {
	const many, days = 50_000, 365
	f, _ := household(t, func(c *kernel.Config) { c.VerifyReads = false; c.Reactions = nil })
	all := make([]domain.Transaction, many)
	var wantSpent, wantIn int64
	for i := range all {
		at, minor, category := time.Date(2025, 1, 1+i%days, 0, 0, 0, 0, time.UTC), int64(100+i), "groceries"
		if i%10 == 0 {
			wantIn += minor
			minor, category = -minor, "pay"
		} else {
			wantSpent += minor
		}
		all[i] = spent(fmt.Sprintf("n%05d", i), fmt.Sprintf("Shop %c%c", 'a'+i%40/10, 'a'+i%10), category, at, minor)
	}
	kerneltest.Seed(t, f, kernel.Transactions, all...)

	store := &countingTxnStore{Storage: f.Store}
	k, err := kernel.New(kernel.Config{Storage: store, Clock: f.Clock, Identity: f.Identity, VerifyReads: false})
	if err != nil {
		t.Fatal(err)
	}
	api := transactions.New(k)

	year := transactions.Time{Kind: transactions.Year, From: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)}
	first := page(t, api, transactions.View{Time: year})
	same(t, "first page counts", []any{first.Count, len(rowIDs(first)), first.Left, len(first.IDs)}, []any{many, 50, many - 50, many})
	same(t, "spent and in", amounts(first.Answer.Spent, first.Answer.In), []int64{wantSpent, wantIn})
	if reads := store.txnLists.Load(); reads != 1 {
		t.Fatalf("cold Page read transactions table %d times, want 1", reads)
	}

	// Second query on unchanged data reuses the decoded cache without re-reading storage.
	grouped := page(t, api, transactions.View{Time: year, By: transactions.ByCategory})
	same(t, "categories", []any{len(grouped.Groups), grouped.Groups[0].ID, grouped.Groups[0].Count, grouped.Groups[0].Total.Amount, len(grouped.Groups[0].Rows),
		grouped.Groups[1].ID, grouped.Groups[1].Count, grouped.Groups[1].Total.Amount},
		[]any{2, "groceries", 45_000, usd(-wantSpent), 10, "pay", 5_000, usd(wantIn)})
	if reads := store.txnLists.Load(); reads != 1 {
		t.Fatalf("warm Page re-read transactions table: total %d, want 1", reads)
	}
}
