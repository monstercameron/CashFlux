// SPDX-License-Identifier: MIT

package dedupe_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func BenchmarkDedupe50000(b *testing.B) {
	base := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	txns := make([]domain.Transaction, 50000)
	for i := range txns {
		txns[i] = domain.Transaction{
			ID:        fmt.Sprintf("t%05d", i),
			AccountID: fmt.Sprintf("a%d", i%5),
			Payee:     fmt.Sprintf("Merchant %d", i%200),
			Date:      base.AddDate(0, 0, -(i % 1800)),
			Amount:    money.New(-int64(100+(i%10000)), "USD"),
			Source:    domain.TxnSourceImported,
		}
	}
	books := dedupe.Books{
		Accounts:     []domain.Account{{ID: "a0"}, {ID: "a1"}, {ID: "a2"}, {ID: "a3"}, {ID: "a4"}},
		Transactions: txns,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := dedupe.Find(books); err != nil {
			b.Fatal(err)
		}
	}
}
