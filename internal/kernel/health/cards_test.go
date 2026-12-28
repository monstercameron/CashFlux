// SPDX-License-Identifier: MIT

package health_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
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
	answer, err := credit.New(h.Kernel).Page(t.Context(), credit.View{})
	if err != nil {
		t.Fatal(err)
	}
	if cards.Percent != 90_00 || cards.Percent != answer.Answer.Percent*100 || len(cards.Cards) != 1 || cards.Limits != usd(100000) {
		t.Errorf("Health says %d of %+v, Credit %d%%", cards.Percent, cards, answer.Answer.Percent)
	}

	only := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000)), owes("line", domain.TypeLineOfCredit, -100000, 0, 900000)}, months(12, 2, 300000, 200000)...)
	for _, factor := range only.page(t).Factors {
		if factor.Kind == health.CardsFactor {
			t.Errorf("without a card: %+v", factor)
		}
	}
}
