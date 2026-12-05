// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestUnbudgetedCutoffEndExcludesFuturePurchasesInCurrentMonth230(t *testing.T) {
	decStart := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	decEnd := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	dec5 := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	dec6 := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

	txns := []domain.Transaction{
		{ID: "t1", Date: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC), CategoryID: "shop", Amount: money.New(-185000, "USD")},
		{ID: "t2", Date: time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC), CategoryID: "shop", Amount: money.New(-42000, "USD")},
	}
	rates := currency.Rates{Base: "USD"}

	// On Dec 5, the Dec 6 $420 purchase must NOT be counted as spent unbudgeted.
	u5, err := ComputeUnbudgeted(nil, nil, txns, decStart, UnbudgetedCutoffEnd(decStart, decEnd, dec5), rates)
	if err != nil {
		t.Fatalf("ComputeUnbudgeted(dec5): %v", err)
	}
	if u5.Total.Amount != 185000 {
		t.Fatalf("Dec 5 unbudgeted total = %d, want 185000 (excluding Dec 6 $420)", u5.Total.Amount)
	}

	// On Dec 6, the Dec 6 $420 purchase IS included.
	u6, err := ComputeUnbudgeted(nil, nil, txns, decStart, UnbudgetedCutoffEnd(decStart, decEnd, dec6), rates)
	if err != nil {
		t.Fatalf("ComputeUnbudgeted(dec6): %v", err)
	}
	if u6.Total.Amount != 227000 {
		t.Fatalf("Dec 6 unbudgeted total = %d, want 227000", u6.Total.Amount)
	}

	// Past month returns full end unchanged.
	novStart := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	if got := UnbudgetedCutoffEnd(novStart, decStart, dec5); !got.Equal(decStart) {
		t.Fatalf("past month cutoff = %v, want %v", got, decStart)
	}
}
