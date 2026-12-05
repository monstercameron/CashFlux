// SPDX-License-Identifier: MIT

package smartcatview

import (
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestMerchantPeerSkipsCreditsAndSplits145(t *testing.T) {
	purchase := domain.Transaction{ID: "t1", Payee: "Sample Market", Amount: money.New(-2500, "USD")}
	credit := domain.Transaction{ID: "t2", Payee: "Sample Market", Amount: money.New(1200, "USD")}
	split := domain.Transaction{
		ID: "t3", Payee: "Sample Market", Amount: money.New(-10000, "USD"),
		Splits: []domain.CategorySplit{
			{CategoryID: "gifts", Amount: money.New(-6000, "USD")},
			{CategoryID: "home", Amount: money.New(-4000, "USD")},
		},
	}
	peerExpense := domain.Transaction{ID: "t4", Payee: "Sample Market", Amount: money.New(-1800, "USD")}
	all := []domain.Transaction{purchase, credit, split, peerExpense}

	if got := MerchantOthers(purchase, all); got != 1 {
		t.Fatalf("MerchantOthers = %d, want 1 (only uncategorized same-direction non-split expense)", got)
	}
	writes, ids := MerchantWrites(purchase, all, "food")
	if len(writes) != 2 || len(ids) != 2 {
		t.Fatalf("MerchantWrites = %v, want [t1 t4]", ids)
	}
	for _, id := range ids {
		if id == "t2" || id == "t3" {
			t.Fatalf("MerchantWrites must not overwrite credit %q or split %q", "t2", "t3")
		}
	}
}

func TestBuildScanBatchContinuesPastFirst40AndCountsEligible146_159(t *testing.T) {
	var txns []domain.Transaction
	for i := 1; i <= 45; i++ {
		txns = append(txns, domain.Transaction{
			ID:     fmt.Sprintf("tx-%02d", i),
			Payee:  fmt.Sprintf("Shop %d", i),
			Amount: money.New(-1000, "USD"),
		})
	}
	cats := []domain.Category{{ID: "c1", Name: "Shopping", Kind: domain.KindExpense}}

	if got := CountEligible(Auto, txns); got != 45 {
		t.Fatalf("CountEligible(Auto) = %d, want 45", got)
	}
	if got := CountEligible(Recat, txns); got != 0 {
		t.Fatalf("CountEligible(Recat) = %d, want 0", got)
	}

	b1 := BuildScanBatch(Auto, txns, cats, 0)
	if len(b1.Sample) != 40 || b1.TotalEligible != 45 || b1.BatchStart != 1 || b1.BatchEnd != 40 || !b1.HasMore || b1.NextOffset != 40 {
		t.Fatalf("batch 1 = len:%d total:%d %d-%d hasMore:%v next:%d", len(b1.Sample), b1.TotalEligible, b1.BatchStart, b1.BatchEnd, b1.HasMore, b1.NextOffset)
	}

	b2 := BuildScanBatch(Auto, txns, cats, b1.NextOffset)
	if len(b2.Sample) != 5 || b2.BatchStart != 41 || b2.BatchEnd != 45 || b2.HasMore || b2.Sample[0].ID != "tx-41" || b2.Sample[4].ID != "tx-45" {
		t.Fatalf("batch 2 = len:%d %d-%d hasMore:%v first:%s", len(b2.Sample), b2.BatchStart, b2.BatchEnd, b2.HasMore, b2.Sample[0].ID)
	}
}
