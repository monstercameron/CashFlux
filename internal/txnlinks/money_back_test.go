// SPDX-License-Identifier: MIT

package txnlinks

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestNetTransactionsClearsMoneyBackWhenLinked(t *testing.T) {
	day := time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)
	purchase := domain.Transaction{ID: "p1", AccountID: "a1", Date: day, CategoryID: "shop", Amount: money.New(-2000, "USD")}
	linked := domain.Transaction{ID: "r1", AccountID: "a1", Date: day, CategoryID: "shop", Amount: money.New(3500, "USD"), MoneyBack: true}
	unlinked := domain.Transaction{ID: "r2", AccountID: "a1", Date: day, CategoryID: "shop", Amount: money.New(1500, "USD"), MoneyBack: true}
	link := domain.TxnLink{ID: "l1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"p1", "r1"}}

	net := NetTransactionsAsOf([]domain.Transaction{purchase, linked, unlinked}, []domain.TxnLink{link}, time.Time{})
	byID := map[string]domain.Transaction{}
	for _, tx := range net {
		byID[tx.ID] = tx
	}
	if byID["p1"].Amount.Amount != 0 {
		t.Fatalf("purchase amount = %d, want 0", byID["p1"].Amount.Amount)
	}
	if byID["r1"].Amount.Amount != 1500 {
		t.Fatalf("linked refund excess = %d, want 1500", byID["r1"].Amount.Amount)
	}
	if byID["r1"].MoneyBack {
		t.Fatalf("linked refund should clear MoneyBack so existing linked-refund rule applies")
	}
	if !byID["r2"].MoneyBack || byID["r2"].Amount.Amount != 1500 {
		t.Fatalf("unlinked money-back should remain intact: %+v", byID["r2"])
	}
}
