// SPDX-License-Identifier: MIT

package lookback_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBookAsOf_LinkedRefundDate(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, time.March, d, 0, 0, 0, 0, time.UTC) }
	usd := func(c int64) money.Money { return money.New(c, "USD") }

	txns := []domain.Transaction{
		{ID: "buy", AccountID: "a1", CategoryID: "c1", Date: day(10), Amount: usd(-100_00)},
		{ID: "ref", AccountID: "a1", CategoryID: "c1", Date: day(25), Amount: usd(100_00)},
	}
	links := []domain.TxnLink{{ID: "l1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"buy", "ref"}}}
	rates := currency.Rates{Base: "USD"}
	march := lookback.Month(day(1))

	// Opened with no date cutoff, then viewed as of Mar 20 (before refund) and Mar 25 (on refund).
	book, err := lookback.New(txns, links, rates, time.Time{}, lookback.Asked{})
	if err != nil {
		t.Fatalf("lookback.New: %v", err)
	}
	before, err := book.AsOf(day(20)).Flow(march)
	if err != nil {
		t.Fatalf("Flow(Mar 20): %v", err)
	}
	if before.Out.Amount.Amount != 100_00 {
		t.Errorf("on Mar 20 Out = %v, want $100.00", before.Out.Amount)
	}
	onDay, err := book.AsOf(day(25)).Flow(march)
	if err != nil {
		t.Fatalf("Flow(Mar 25): %v", err)
	}
	if onDay.Out.Amount.Amount != 0 {
		t.Errorf("on Mar 25 Out = %v, want $0.00", onDay.Out.Amount)
	}
}
