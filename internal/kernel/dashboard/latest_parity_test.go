// SPDX-License-Identifier: MIT

package dashboard

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

func referenceLatest(txns []domain.Transaction, before time.Time, limit int) []domain.Transaction {
	past := make([]domain.Transaction, 0, len(txns))
	for _, t := range txns {
		if t.Date.Before(before) {
			past = append(past, t)
		}
	}
	if limit <= 0 {
		limit = len(past)
	}
	return ledger.Recent(past, limit)
}

func TestLatestTopMatchesReference(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	txns := []domain.Transaction{
		{ID: "future", AccountID: "a1", Date: day(25), Amount: money.New(-100, "USD")},
		{ID: "eq-c", AccountID: "a1", Date: day(20), Amount: money.New(-200, "EUR")},
		{ID: "eq-a", AccountID: "a1", Date: day(20), Amount: money.New(500, "USD"), TransferAccountID: "a2"},
		{ID: "eq-b", AccountID: "a1", Date: day(20), Amount: money.New(-300, "CHF"), Splits: []domain.CategorySplit{{CategoryID: "c1", Amount: money.New(-300, "CHF")}}},
		{ID: "mid", AccountID: "arch", Date: day(15), Amount: money.New(400, "USD")},
		{ID: "old", AccountID: "a1", Date: day(1), Amount: money.New(-50, "JPY")},
		{ID: "zero", AccountID: "a1", Date: day(10), Amount: money.Zero("USD")},
	}
	before := day(23)
	for _, limit := range []int{1, 2, 3, 5, 6, 10} {
		got := latestTop(txns, before, limit)
		want := referenceLatest(txns, before, limit)
		var gotIDs, wantIDs []string
		for _, tx := range got {
			gotIDs = append(gotIDs, tx.ID)
		}
		for _, tx := range want {
			wantIDs = append(wantIDs, tx.ID)
		}
		if !slices.Equal(gotIDs, wantIDs) {
			t.Errorf("limit %d: got %v, want %v", limit, gotIDs, wantIDs)
		}
	}
}
