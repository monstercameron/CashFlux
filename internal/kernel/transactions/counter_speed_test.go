// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

type txnGetCountingStore struct {
	kernel.Storage
	txnGets atomic.Int64
}

func (s *txnGetCountingStore) Get(ctx context.Context, at kernel.Version, table, id string) (json.RawMessage, error) {
	if table == kernel.Transactions.Table() {
		s.txnGets.Add(1)
	}
	return s.Storage.Get(ctx, at, table, id)
}

func TestCounterOfAvoidsPerLinkStorageGets(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	now := time.Date(2026, time.April, 15, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(now)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
	)
	const pairs = 50
	txns := make([]domain.Transaction, 0, pairs*2+1)
	links := make([]domain.TxnLink, 0, pairs)
	for i := range pairs {
		buyID := fmt.Sprintf("buy-%03d", i)
		refID := fmt.Sprintf("ref-%03d", i)
		day := time.Date(2026, time.April, 1+(i%14), 0, 0, 0, 0, time.UTC)
		txns = append(txns,
			domain.Transaction{ID: buyID, AccountID: "chk", CategoryID: "food", Payee: "Shop", Date: day, Amount: money.New(-10_000, "USD")},
			domain.Transaction{ID: refID, AccountID: "chk", CategoryID: "food", Payee: "Shop", Date: day, Amount: money.New(2_500, "USD")},
		)
		links = append(links, domain.RefundLink(buyID, refID, day))
	}
	kerneltest.Seed(t, f, kernel.Transactions, txns...)
	kerneltest.Seed(t, f, kernel.TxnLinks, links...)

	store := &txnGetCountingStore{Storage: f.Store}
	k, err := kernel.New(kernel.Config{Storage: store, Clock: f.Clock, Identity: f.Identity, VerifyReads: false})
	if err != nil {
		t.Fatal(err)
	}
	svc := New(k).(service)
	if _, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (int, error) {
		b, err := readBooks(r, k.Now())
		if err != nil {
			return 0, err
		}
		if _, err := b.counterOf(); err != nil {
			return 0, err
		}
		return 0, nil
	}); err != nil {
		t.Fatal(err)
	}
	// Before switching counterOf to kernel.Each over the decoded table, 50 refund pairs issued 100 storage Get calls.
	if gets := store.txnGets.Load(); gets != 0 {
		t.Fatalf("counterOf issued %d storage Get calls on transactions table, want 0", gets)
	}
	p, err := svc.Page(t.Context(), View{Time: Time{Kind: ThisMonth}})
	if err != nil {
		t.Fatal(err)
	}
	// Each of the 50 pairs nets to $75.00 spent ($3,750.00 total) and $0.00 income.
	if p.Answer.Spent.Amount.Amount != pairs*7_500 || p.Answer.In.Amount.Amount != 0 {
		t.Fatalf("unexpected netted totals: spent=%v in=%v", p.Answer.Spent, p.Answer.In)
	}
}
