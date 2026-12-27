// SPDX-License-Identifier: MIT

package transactions_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

var errRead = errors.New("the storage did not answer")

// failsOnce is a storage whose read number at fails, counted from 1. All others succeed.
type failsOnce struct {
	kernel.Storage
	at, reads int
	table     string
}

func (s *failsOnce) fails(table string) bool {
	if s.reads++; s.reads != s.at {
		return false
	}
	s.table = table
	return true
}

func (s *failsOnce) List(ctx context.Context, at kernel.Version, table string) ([]kernel.Record, error) {
	if s.fails(table) {
		return nil, errRead
	}
	return s.Storage.List(ctx, at, table)
}

func (s *failsOnce) Get(ctx context.Context, at kernel.Version, table, id string) (json.RawMessage, error) {
	if s.fails(table) {
		return nil, errRead
	}
	return s.Storage.Get(ctx, at, table, id)
}

// TestEveryFailedReadReachesThePage fails each read of each query in turn. An answer that comes anyway
// could be empty or too small without anybody noticing.
func TestEveryFailedReadReachesThePage(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.April, 15, 12, 0, 0, 0, time.UTC))
	day := func(month time.Month, day int) time.Time { return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC) }
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "out", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "g", Payee: "Savings", Date: day(4, 10), Amount: usd(-5000)},
		domain.Transaction{ID: "in", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "g", Payee: "Checking", Date: day(4, 10), Amount: usd(5000)},
		domain.Transaction{ID: "one", AccountID: "chk", Payee: "Cafe", CategoryID: "food", Date: day(1, 5), Amount: usd(-1000)},
		domain.Transaction{ID: "two", AccountID: "chk", Payee: "Cafe", CategoryID: "food", Date: day(2, 5), Amount: usd(-1000)},
		domain.Transaction{ID: "three", AccountID: "chk", Payee: "Cafe", CategoryID: "food", Date: day(3, 5), Amount: usd(-1000)},
		domain.Transaction{ID: "high", AccountID: "chk", Payee: "Cafe", Date: day(4, 5), Amount: usd(-3500)},
		domain.Transaction{ID: "back", AccountID: "chk", Payee: "Cafe", Date: day(4, 7), Amount: usd(500)})
	kerneltest.Seed(t, f, kernel.TxnLinks,
		domain.TxnLink{ID: "refund", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"high", "back"}})

	cleared := true
	queries := map[string]func(context.Context, transactions.API) error{
		"Page": func(ctx context.Context, a transactions.API) error {
			_, err := a.Page(ctx, transactions.View{})
			return err
		},
		"Review": func(ctx context.Context, a transactions.API) error {
			_, err := a.Review(ctx, transactions.View{})
			return err
		},
		"Calendar": func(ctx context.Context, a transactions.API) error {
			_, err := a.Calendar(ctx, transactions.View{})
			return err
		},
		"Export": func(ctx context.Context, a transactions.API) error {
			_, err := a.Export(ctx, transactions.View{}, []string{"high"})
			return err
		},
		"Transaction": func(ctx context.Context, a transactions.API) error { _, err := a.Transaction(ctx, "high"); return err },
		"Transfer":    func(ctx context.Context, a transactions.API) error { _, err := a.Transaction(ctx, "out"); return err },
		"Form": func(ctx context.Context, a transactions.API) error {
			_, err := a.Form(ctx, "high", transactions.Seed{})
			return err
		},
		"New form": func(ctx context.Context, a transactions.API) error {
			_, err := a.Form(ctx, "", transactions.Seed{})
			return err
		},
		"Read": func(ctx context.Context, a transactions.API) error {
			_, err := a.Read(ctx, "12 Cafe yesterday")
			return err
		},
		"Filing": func(ctx context.Context, a transactions.API) error {
			_, err := a.Filing(ctx, "high", transactions.View{})
			return err
		},
		"SplitForm":    func(ctx context.Context, a transactions.API) error { _, err := a.SplitForm(ctx, "high"); return err },
		"Counterparts": func(ctx context.Context, a transactions.API) error { _, err := a.Counterparts(ctx, "high"); return err },
		"LinkOffer": func(ctx context.Context, a transactions.API) error {
			_, err := a.LinkOffer(ctx, "one", "cafe")
			return err
		},
		"PreviewChange": func(ctx context.Context, a transactions.API) error {
			_, err := a.PreviewChange(ctx, transactions.Change{Transactions: []transactions.Ref{{ID: "high"}}, Cleared: &cleared})
			return err
		},
	}
	for name, ask := range queries {
		t.Run(name, func(t *testing.T) {
			for at := 1; ; at++ {
				storage := &failsOnce{Storage: f.Store, at: at}
				k, err := kernel.New(kernel.Config{Storage: storage, Clock: f.Clock, Identity: f.Identity})
				if err != nil {
					t.Fatal(err)
				}
				err = ask(t.Context(), transactions.New(k))
				if storage.table == "" { // fewer reads than that: each one has failed once
					if err != nil {
						t.Fatalf("without a failed read: %v", err)
					}
					if at < 5 {
						t.Fatalf("only %d reads were tried", at-1)
					}
					return
				}
				if !errors.Is(err, errRead) {
					t.Errorf("read %d (%s) failed and the page was told %v", at, storage.table, err)
				}
			}
		})
	}
}
