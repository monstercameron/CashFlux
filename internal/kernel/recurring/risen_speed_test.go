// SPDX-License-Identifier: MIT

package recurring

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/subscriptions"
)

// TestRisenMemoizesDescNormalization verifies risen detects price increases accurately while
// avoiding per-transaction ConfirmKey string allocations across 3,000 transactions.
func TestRisenMemoizesDescNormalization(t *testing.T) {
	today := time.Date(2026, time.December, 20, 0, 0, 0, 0, time.UTC)
	txns := make([]domain.Transaction, 0, 3006)
	for i := range 3000 {
		desc := fmt.Sprintf("Neighborhood Market %d", i%40)
		txns = append(txns, domain.Transaction{
			ID:        fmt.Sprintf("tx-%05d", i),
			AccountID: "chk",
			Date:      today.AddDate(0, 0, -(i % 3650)),
			Desc:      desc,
			Amount:    money.New(-2500, "USD"),
		})
	}
	// Add a subscription whose price rose from $10 to $15 across recent months.
	for i, amt := range []int64{-1000, -1000, -1000, -1500, -1500} {
		txns = append(txns, domain.Transaction{
			ID:        fmt.Sprintf("sub-%d", i),
			AccountID: "chk",
			Date:      today.AddDate(0, -(5 - i), 0),
			Payee:     "StreamBox",
			Desc:      "StreamBox",
			Amount:    money.New(amt, "USD"),
		})
	}
	b := records{
		Book: dues.Book{
			Transactions: txns,
			Rates:        currency.Rates{Base: "USD"},
			Today:        today,
		},
		now: today,
	}
	names := map[string]bool{
		subscriptions.ConfirmKey("StreamBox"): true,
		subscriptions.ConfirmKey("Rent"):      true,
	}
	got, err := b.risen(names)
	if err != nil {
		t.Fatalf("risen: %v", err)
	}
	if got["streambox"] != 50 {
		t.Fatalf("risen[streambox] = %d, want 50", got["streambox"])
	}

	// Before memoizing ConfirmKey(t.Desc), 3,000 expenses did ~3,000+ allocations here.
	allocs := testing.AllocsPerRun(5, func() {
		out, err := b.risen(names)
		if err != nil || out["streambox"] != 50 {
			t.Fatalf("unexpected risen result: %v (%v)", out, err)
		}
	})
	t.Logf("3000-txn risen allocs = %.0f", allocs)
	if allocs > 250 {
		t.Fatalf("risen over 3000 transactions did %.0f allocations (limit 250)", allocs)
	}
}
