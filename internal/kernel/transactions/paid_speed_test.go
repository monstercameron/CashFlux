// SPDX-License-Identifier: MIT

package transactions

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestPaidBookMedianParityAndZeroAllocTimes(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	now := time.Date(2026, time.April, 15, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(now)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
	)
	// 300 distinct shops (4 payments each in the last year) plus one high outlier.
	txns := make([]domain.Transaction, 0, 1205)
	for s := range 300 {
		payee := fmt.Sprintf("Shop %03d", s)
		for j := range 4 {
			amt := int64(-(1000 + j*200))
			if s == 0 && j == 3 {
				amt = -5000 // 5x usual (~1200)
			}
			txns = append(txns, domain.Transaction{
				ID:         fmt.Sprintf("p-%03d-%d", s, j),
				AccountID:  "chk",
				CategoryID: "food",
				Payee:      payee,
				Desc:       payee,
				Date:       now.AddDate(0, 0, -(j+1)*10),
				Amount:     money.New(amt, "USD"),
				Source:     domain.TxnSourceManual,
			})
		}
	}
	kerneltest.Seed(t, f, kernel.Transactions, txns...)

	if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
		b, err := readBooks(r, now)
		if err != nil {
			return 0, err
		}
		// Verify parity between times() and spentAt() median across sample transactions.
		for _, tx := range txns[:20] {
			got, err := b.times(tx)
			if err != nil {
				return 0, err
			}
			others, err := b.spentAt(b.shop(tx), tx.Amount.Currency, tx.ID)
			if err != nil {
				return 0, err
			}
			want := 0
			if len(others) >= enoughPayments && others[len(others)/2] != 0 {
				want = int(tx.Amount.Abs().Amount / others[len(others)/2])
			}
			if got != want {
				t.Fatalf("times(%s) = %d, want %d (others=%v)", tx.ID, got, want, others)
			}
		}
		// Warm shop names for the first 50 rows so we measure b.times() itself.
		sample := txns[:50]
		for _, tx := range sample {
			_ = b.shop(tx)
		}
		// Warm paidBook, then verify repeated b.times() calls allocate zero slices.
		if _, err := b.paidBook(); err != nil {
			return 0, err
		}
		timesAllocs := testing.AllocsPerRun(10, func() {
			for _, tx := range sample {
				if _, err := b.times(tx); err != nil {
					t.Fatal(err)
				}
			}
		})
		t.Logf("b.times() x50 allocs: %.0f", timesAllocs)
		if timesAllocs != 0 {
			t.Fatalf("b.times() x50 allocated %.0f objects, want 0", timesAllocs)
		}
		return 0, nil
	}); err != nil {
		t.Fatal(err)
	}
}
