// SPDX-License-Identifier: MIT

package duplicates

import (
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestEffectChecksNegOverflowInsteadOfPanicking(t *testing.T) {
	if _, err := money.New(math.MinInt64, "USD").NegChecked(); err == nil {
		t.Fatal("expected overflow error from NegChecked on math.MinInt64")
	}
	acct := domain.Account{ID: "card", Name: "Card", Currency: "USD", Class: domain.ClassLiability}
	txn := domain.Transaction{ID: "t1", AccountID: "card", Amount: money.New(math.MinInt64, "USD")}
	p := &plan{
		b:      &books{accounts: map[string]domain.Account{"card": acct}},
		before: []domain.Transaction{txn},
		after:  []domain.Transaction{txn},
	}
	// Identical before/after on a liability account with math.MinInt64 must return an overflow error, never panic.
	if _, _, err := p.effect(acct, []domain.Transaction{txn}); err == nil {
		t.Fatal("expected overflow error from effect on math.MinInt64, got nil")
	}
}
