// SPDX-License-Identifier: MIT

package txnfilter

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestSortWithLabelsMatchesApplyWithLabels(t *testing.T) {
	baseDate := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	txns := []domain.Transaction{
		{ID: "t3", Date: baseDate.AddDate(0, 0, 5), Desc: "Groceries", CategoryID: "c2", AccountID: "a1", Amount: money.New(-4500, "USD")},
		{ID: "t1", Date: baseDate.AddDate(0, 0, 1), Desc: "Alpha", CategoryID: "c1", AccountID: "a2", Amount: money.New(120000, "USD")},
		{ID: "t2", Date: baseDate.AddDate(0, 0, 3), Desc: "Coffee", CategoryID: "", AccountID: "a1", Amount: money.New(-650, "USD")},
		{ID: "t4", Date: baseDate.AddDate(0, 0, 3), Desc: "Dining", CategoryID: "c1", AccountID: "a1", Amount: money.New(-3200, "USD")},
	}
	labels := Labels{
		Account:  map[string]string{"a1": "Checking", "a2": "Savings"},
		Category: map[string]string{"c1": "Dining", "c2": "Groceries"},
	}

	for _, key := range SortKeys {
		for _, dir := range []string{Asc, Desc} {
			t.Run(key+"_"+dir, func(t *testing.T) {
				c := Criteria{Sort: key, Dir: dir}
				want := ApplyWithLabels(txns, c, labels)
				got := SortWithLabels(txns, c, labels)
				if len(got) != len(want) {
					t.Fatalf("len = %d, want %d", len(got), len(want))
				}
				for i := range want {
					if got[i].ID != want[i].ID {
						t.Fatalf("index %d: got %q, want %q", i, got[i].ID, want[i].ID)
					}
				}
			})
		}
	}
}

func BenchmarkSortWithLabels10k(b *testing.B) {
	baseDate := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	txns := make([]domain.Transaction, 10000)
	for i := range txns {
		txns[i] = domain.Transaction{
			ID:         fmt.Sprintf("tx-%05d", i),
			Date:       baseDate.AddDate(0, 0, i%365),
			Desc:       fmt.Sprintf("Merchant %03d", i%250),
			CategoryID: fmt.Sprintf("cat-%02d", i%20),
			AccountID:  fmt.Sprintf("acc-%02d", i%8),
			Amount:     money.New(int64((i%500)-250)*100, "USD"),
		}
	}
	c := Criteria{Sort: "amount", Dir: Desc}
	labels := Labels{}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = SortWithLabels(txns, c, labels)
	}
}
