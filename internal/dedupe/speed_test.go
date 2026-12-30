// SPDX-License-Identifier: MIT

package dedupe_test

import (
	"fmt"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func seedDedupeBooks(count int) dedupe.Books {
	base := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	txns := make([]domain.Transaction, count)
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
	if count >= 2 {
		// Guaranteed duplicate pair (same account, day, amount, payee; manual + imported).
		txns[0] = domain.Transaction{
			ID: "dup-manual", AccountID: "a0", Payee: "Exact Coffee",
			Date: base, Amount: money.New(-450, "USD"), Source: domain.TxnSourceManual,
		}
		txns[1] = domain.Transaction{
			ID: "dup-file", AccountID: "a0", Payee: "Exact Coffee",
			Date: base, Amount: money.New(-450, "USD"), Source: domain.TxnSourceImported,
		}
	}
	return dedupe.Books{
		Accounts:     []domain.Account{{ID: "a0"}, {ID: "a1"}, {ID: "a2"}, {ID: "a3"}, {ID: "a4"}},
		Transactions: txns,
	}
}

func TestDedupe50000(t *testing.T) {
	books := seedDedupeBooks(50_000)
	groups, err := dedupe.Find(books)
	if err != nil {
		t.Fatal(err)
	}
	foundPair := false
	for _, g := range groups {
		if g.Has("dup-manual") && g.Has("dup-file") && g.Likely {
			foundPair = true
			break
		}
	}
	if !foundPair {
		t.Fatalf("expected seeded duplicate pair in %d groups", len(groups))
	}
	// Verify scaling is not quadratic by checking Apart callback count stays well below pair count.
	var checks int
	books.Apart = func(a, b string) (bool, error) {
		checks++
		return false, nil
	}
	if _, err := dedupe.Find(books); err != nil {
		t.Fatal(err)
	}
	// For 50,000 txns, all-pairs would be > 1.2 billion comparisons.
	if checks >= 100_000 {
		t.Errorf("Apart called %d times on 50,000 transactions; expected bucketed lookup", checks)
	}
}

func BenchmarkDedupe50000(b *testing.B) {
	books := seedDedupeBooks(50_000)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := dedupe.Find(books); err != nil {
			b.Fatal(err)
		}
	}
}

// Transfers that nothing is near to cost one copy each, not one for every time a list of them grows
// and two more for their pair.
func TestTransfersAreCopiedOnce(t *testing.T) {
	const count = 2000
	day := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	books := dedupe.Books{Accounts: []domain.Account{{ID: "a"}, {ID: "b"}}}
	for i := range count / 2 {
		out := domain.Transaction{ID: fmt.Sprintf("t%04d-out", i), AccountID: "a", TransferAccountID: "b", Date: day.AddDate(0, 0, i), Amount: money.New(int64(-1000-i), "USD")}
		in := domain.Transaction{ID: fmt.Sprintf("t%04d-in", i), AccountID: "b", TransferAccountID: "a", Date: out.Date, Amount: out.Amount.Neg()}
		books.Transactions = append(books.Transactions, out, in)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	found, err := dedupe.Find(books)
	runtime.ReadMemStats(&after)
	if err != nil || len(found) != 0 {
		t.Fatalf("Find = %d copies, %v", len(found), err)
	}
	each := (after.TotalAlloc - before.TotalAlloc) / count
	if size := uint64(reflect.TypeFor[domain.Transaction]().Size()); each > 4*size { // with what finds its other side
		t.Errorf("a transfer takes %d bytes, more than four times its own %d", each, size)
	}
}
