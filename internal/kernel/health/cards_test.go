// SPDX-License-Identifier: MIT

package health_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/health"
)

// A line of credit is no card: "card limits in use" is about credit cards, as on the Credit page.
func TestALineOfCreditIsNoCard(t *testing.T) {
	h := household(t, []domain.Account{
		holds("checking", domain.TypeChecking, usd(500000)),
		owes("visa", domain.TypeCreditCard, -90000, 0, 100000),
		owes("line", domain.TypeLineOfCredit, -100000, 0, 900000),
	}, months(12, 2, 300000, 200000)...)
	cards := h.page(t).Cards
	if cards.Percent != 90_00 || len(cards.Cards) != 1 || cards.Limits != usd(100000) {
		t.Errorf("Health says %+v", cards)
	}

	only := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000)), owes("line", domain.TypeLineOfCredit, -100000, 0, 900000)}, months(12, 2, 300000, 200000)...)
	for _, factor := range only.page(t).Factors {
		if factor.Kind == health.CardsFactor {
			t.Errorf("without a card: %+v", factor)
		}
	}
}
