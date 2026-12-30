// SPDX-License-Identifier: MIT

package txnlinks

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestNetAdjustmentsAsOf_FutureAndExcludedRefund(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, time.March, d, 0, 0, 0, 0, time.UTC) }
	usd := func(c int64) money.Money { return money.New(c, "USD") }

	buy := domain.Transaction{ID: "buy", Date: day(10), Amount: usd(-100_00)}
	ref := domain.Transaction{ID: "ref", Date: day(25), Amount: usd(100_00)}
	link := domain.TxnLink{ID: "l-1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"buy", "ref"}}

	// Before refund day: refund does not lower purchase yet.
	if adj := NetAdjustmentsAsOf([]domain.Transaction{buy, ref}, []domain.TxnLink{link}, day(20)); len(adj) != 0 {
		t.Fatalf("before refund day: got %v, want empty", adj)
	}
	// On refund day: refund lowers purchase.
	if adj := NetAdjustmentsAsOf([]domain.Transaction{buy, ref}, []domain.TxnLink{link}, day(25)); adj["buy"].Amount != 100_00 || adj["ref"].Amount != -100_00 {
		t.Fatalf("on refund day: got %v, want buy=+10000 ref=-10000", adj)
	}
	// Refund excluded from reports: lowers nothing.
	refExcl := ref
	refExcl.Date = day(12)
	refExcl.ExcludeFromReports = true
	if adj := NetAdjustmentsAsOf([]domain.Transaction{buy, refExcl}, []domain.TxnLink{link}, day(20)); len(adj) != 0 {
		t.Fatalf("excluded refund: got %v, want empty", adj)
	}
	// Purchase excluded from reports: does not swallow counted refund.
	buyExcl := buy
	buyExcl.ExcludeFromReports = true
	refPast := ref
	refPast.Date = day(12)
	if adj := NetAdjustmentsAsOf([]domain.Transaction{buyExcl, refPast}, []domain.TxnLink{link}, day(20)); len(adj) != 0 {
		t.Fatalf("excluded purchase: got %v, want empty", adj)
	}
}

func TestARefundCountsByItselfUntilItsPurchase(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 7, d, 0, 0, 0, 0, time.UTC) }
	rows := []domain.Transaction{
		{ID: "buy", Date: day(20), Amount: money.New(-100_00, "USD")},
		{ID: "ref", Date: day(5), Amount: money.New(30_00, "USD")},
	}
	links := []domain.TxnLink{domain.RefundLink("buy", "ref", day(5))}
	for today, adjusted := range map[int]int{5: 0, 19: 0, 20: 2, 25: 2} {
		if got := NetAdjustmentsAsOf(rows, links, day(today)); len(got) != adjusted {
			t.Errorf("on day %d: %v", today, got)
		}
	}
}
