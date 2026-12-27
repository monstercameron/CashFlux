// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestNettedLedgerScalesPartialRefundOnSplitPurchase142(t *testing.T) {
	novStart := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	decStart := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	rates := currency.Rates{Base: "USD"}

	orig := domain.Transaction{
		ID: "orig", Date: time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC),
		Amount: money.New(-10000, "USD"),
		Splits: []domain.CategorySplit{
			{CategoryID: "food", Amount: money.New(-6000, "USD")},
			{CategoryID: "home", Amount: money.New(-4000, "USD")},
		},
	}
	ref := domain.Transaction{
		ID: "ref", Date: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC),
		Amount: money.New(5000, "USD"),
	}
	links := []domain.TxnLink{{ID: "l1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"orig", "ref"}}}
	ledger := NewNettedLedgerWithLater([]domain.Transaction{orig, ref}, links)

	bFood := domain.Budget{ID: "b-food", CategoryID: "food", Limit: money.New(10000, "USD")}
	bHome := domain.Budget{ID: "b-home", CategoryID: "home", Limit: money.New(10000, "USD")}
	stFood, err := Evaluate(bFood, ledger, novStart, decStart, rates, DefaultNearThreshold)
	if err != nil {
		t.Fatalf("Evaluate food: %v", err)
	}
	stHome, err := Evaluate(bHome, ledger, novStart, decStart, rates, DefaultNearThreshold)
	if err != nil {
		t.Fatalf("Evaluate home: %v", err)
	}
	if stFood.Spent.Amount != 3000 || stHome.Spent.Amount != 2000 {
		t.Fatalf("netted split budgets = food:%d home:%d, want 3000/2000", stFood.Spent.Amount, stHome.Spent.Amount)
	}
}
