// SPDX-License-Identifier: MIT

package txnlinks

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestRefundCandidatesSupportsMultiplePartialRefunds131(t *testing.T) {
	orig := domain.Transaction{
		ID: "orig-1", Date: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		Payee: "Corner Store", Amount: money.New(-10000, "EUR"),
	}
	ref1 := domain.Transaction{
		ID: "ref-1", Date: time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC),
		Payee: "Corner Store", Amount: money.New(3000, "EUR"),
	}
	ref2 := domain.Transaction{
		ID: "ref-2", Date: time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC),
		Payee: "Corner Store", Amount: money.New(2000, "EUR"),
	}
	refTooBig := domain.Transaction{
		ID: "ref-3", Date: time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC),
		Payee: "Corner Store", Amount: money.New(7500, "EUR"),
	}
	txns := []domain.Transaction{orig, ref1, ref2, refTooBig}

	// After pairing €30 refund, €70 remains refundable so €20 refund still sees orig-1.
	links1 := []domain.TxnLink{{ID: "l1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"orig-1", "ref-1"}}}
	refunded, remaining := RemainingRefundable(orig, txns, links1)
	if refunded != 3000 || remaining != 7000 {
		t.Fatalf("RemainingRefundable = (%d, %d), want (3000, 7000)", refunded, remaining)
	}
	cands2 := RefundCandidates(ref2, txns, links1)
	if len(cands2) != 1 || cands2[0].ID != "orig-1" {
		t.Fatalf("RefundCandidates(ref2) = %+v, want [orig-1]", cands2)
	}
	// A €75 refund exceeds the remaining €70 so it must NOT match.
	if candsBig := RefundCandidates(refTooBig, txns, links1); len(candsBig) != 0 {
		t.Fatalf("RefundCandidates(refTooBig) = %+v, want empty", candsBig)
	}
	// Pairing both €30 and €20 nets orig-1 to -€50.
	links2 := append(links1, domain.TxnLink{ID: "l2", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"orig-1", "ref-2"}})
	netted := NetTransactionsAsOf(txns, links2, time.Time{})
	if netted[0].Amount.Amount != -5000 {
		t.Fatalf("netted orig amount = %d, want -5000", netted[0].Amount.Amount)
	}
}
