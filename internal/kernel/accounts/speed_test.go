// SPDX-License-Identifier: MIT

package accounts_test

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

type countingAccountsStore struct {
	kernel.Storage
	txnLists atomic.Int64
}

func (c *countingAccountsStore) List(ctx context.Context, at kernel.Version, table string) ([]kernel.Record, error) {
	if table == kernel.Transactions.Table() {
		c.txnLists.Add(1)
	}
	return c.Storage.List(ctx, at, table)
}

func TestHundredAccountsFiftyThousandTransactions(t *testing.T) {
	const numAccounts = 100
	const numAssets = 80
	const numTxns = 50_000

	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	setRates(t, f, nil)

	accts := make([]domain.Account, numAccounts)
	expected := make(map[string]int64, numAccounts)
	var wantOwned, wantOwed, wantCash, wantCards int64

	for i := range numAccounts {
		id := fmt.Sprintf("acct-%02d", i)
		if i < numAssets {
			kind := domain.TypeChecking
			if i%2 == 1 {
				kind = domain.TypeSavings
			}
			opening := int64(1000_00)
			accts[i] = in("USD", asset(id, fmt.Sprintf("Asset %02d", i), kind), opening)
			expected[id] = opening
		} else {
			accts[i] = in("USD", debt(id, fmt.Sprintf("Card %02d", i), domain.TypeCreditCard, domain.LiabilityNegativeOwed), 0)
			expected[id] = 0
		}
	}
	kerneltest.Seed(t, f, kernel.Accounts, accts...)

	today := f.Today()
	txns := make([]domain.Transaction, numTxns)
	for j := range numTxns {
		idx := j % numAccounts
		id := fmt.Sprintf("acct-%02d", idx)
		var minor int64
		if idx < numAssets {
			minor = int64(100 + (j % 50))
			if j%3 == 0 {
				minor = -minor
			}
		} else {
			minor = -int64(200 + (j % 50))
		}
		expected[id] += minor
		txns[j] = domain.Transaction{
			ID:        fmt.Sprintf("t%05d", j),
			AccountID: id,
			Date:      today.AddDate(0, 0, -(j % 365)),
			Payee:     "Shop",
			Desc:      "Entry",
			Amount:    usd(minor),
			Source:    domain.TxnSourceManual,
			Cleared:   true,
		}
	}
	kerneltest.Seed(t, f, kernel.Transactions, txns...)

	for i := range numAccounts {
		bal := expected[fmt.Sprintf("acct-%02d", i)]
		if bal >= 0 {
			wantOwned += bal
			if i < numAssets {
				wantCash += bal
			}
		} else {
			wantOwed += -bal
			if i >= numAssets {
				wantCards += -bal
			}
		}
	}

	store := &countingAccountsStore{Storage: f.Store}
	k, err := kernel.New(kernel.Config{Storage: store, Clock: f.Clock, Identity: f.Identity, VerifyReads: false})
	if err != nil {
		t.Fatal(err)
	}
	api := accounts.New(k)

	got := page(t, api, accounts.View{})
	if got.Accounts != numAccounts {
		t.Fatalf("Accounts = %d, want %d", got.Accounts, numAccounts)
	}
	if got.Opening.Owned.Amount.Amount != wantOwned || got.Opening.Owed.Amount.Amount != wantOwed {
		t.Fatalf("owned/owed = %d/%d, want %d/%d", got.Opening.Owned.Amount.Amount, got.Opening.Owed.Amount.Amount, wantOwned, wantOwed)
	}
	if got.Opening.Cash.Amount.Amount != wantCash || got.Opening.Cards.Amount.Amount != wantCards {
		t.Fatalf("cash/cards = %d/%d, want %d/%d", got.Opening.Cash.Amount.Amount, got.Opening.Cards.Amount.Amount, wantCash, wantCards)
	}
	if reads := store.txnLists.Load(); reads != 1 {
		t.Fatalf("cold Page read transactions table %d times, want 1", reads)
	}

	// Opening one account returns the exact matching balance and history without re-reading storage.
	detail, err := api.Details(t.Context(), "acct-00", 90)
	if err != nil {
		t.Fatalf("Details(acct-00): %v", err)
	}
	if detail.Row.Amount == nil || detail.Row.Amount.Amount != expected["acct-00"] {
		t.Fatalf("Details(acct-00) balance = %v, want %d", detail.Row.Amount, expected["acct-00"])
	}
	if reads := store.txnLists.Load(); reads != 1 {
		t.Fatalf("Details re-read transactions table: total %d, want 1", reads)
	}
	_ = time.Second
}
