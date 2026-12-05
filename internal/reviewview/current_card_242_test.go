// SPDX-License-Identifier: MIT

package reviewview

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
	"github.com/monstercameron/CashFlux/internal/reviewscope"
)

func TestCurrentCardForTxnFocusesSelectedCharge242(t *testing.T) {
	rows := []Row{
		{
			Group: reviewqueue.Group{
				Key: "other-merchant",
				Items: []domain.Transaction{
					{ID: "tx-other", Payee: "Other", Amount: money.New(-675, "USD")},
				},
			},
		},
		{
			Group: reviewqueue.Group{
				Key: "coffee-shop",
				Items: []domain.Transaction{
					{ID: "tx-coffee-1", Payee: "Blue Bottle", Amount: money.New(-675, "USD")},
					{ID: "tx-coffee-68", Payee: "Blue Bottle", Amount: money.New(-6800, "USD")},
				},
			},
		},
	}

	card := CurrentCardForTxn(rows, 0, "", "", reviewscope.CommitMerchant, "tx-coffee-68")
	if card.At != 1 {
		t.Fatalf("At = %d, want 1", card.At)
	}
	if card.Txn.ID != "tx-coffee-68" {
		t.Fatalf("Txn.ID = %q, want %q", card.Txn.ID, "tx-coffee-68")
	}
	if card.Commit != reviewscope.CommitCharge {
		t.Fatalf("Commit = %q, want %q", card.Commit, reviewscope.CommitCharge)
	}
	if len(card.Targets) != 1 || card.Targets[0] != "tx-coffee-68" {
		t.Fatalf("Targets = %v, want [tx-coffee-68]", card.Targets)
	}
}
