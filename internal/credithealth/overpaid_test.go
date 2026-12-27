// SPDX-License-Identifier: MIT

package credithealth_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/credithealth"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A card that was paid too much uses nothing of its limit, whichever way it stores what is owed. It used
// to count as if that much were owed, and somebody was told to pay for a card that owes them money.
func TestAnOverpaidCardUsesNothing(t *testing.T) {
	card := func(sign domain.LiabilitySign) domain.Account {
		return domain.Account{ID: "card", Name: "Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD", CreditLimit: money.New(100000, "USD"), LiabilitySign: sign}
	}
	for _, tt := range []struct {
		name          string
		sign          domain.LiabilitySign
		balance       int64
		percent, to30 int64
	}{
		{"owes, stored above zero", domain.LiabilityPositiveOwed, 50000, 50, 20000},
		{"owes, stored below zero", domain.LiabilityNegativeOwed, -50000, 50, 20000},
		{"overpaid, stored above zero", domain.LiabilityPositiveOwed, -50000, 0, 0},
		{"overpaid, stored below zero", domain.LiabilityNegativeOwed, 50000, 0, 0},
	} {
		got := credithealth.EvaluateWithRates(credithealth.Inputs{Accounts: []domain.Account{card(tt.sign)}, Balances: map[string]int64{"card": tt.balance}, Now: baseNow}, currency.Rates{Base: "USD"})
		if got.UtilErr != nil || got.UtilPct != tt.percent || got.PayTo30.Amount != tt.to30 || got.Cards[0].UtilPct != tt.percent {
			t.Errorf("%s: %d%% used, pay %v, card %+v", tt.name, got.UtilPct, got.PayTo30, got.Cards[0])
		}
	}
}
