// SPDX-License-Identifier: MIT

package health_test

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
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

// Health, Credit and Studio say the same percentage of the limits, whatever the cards are worth: in a weak currency
// the amounts of a card may round to nothing in dollars, and francs have no exchange rate here.
func TestEveryPageSaysTheSameOfTheLimits(t *testing.T) {
	seen, unpriced, unlimited := map[int]bool{}, 0, 0
	for round := range uint64(300) {
		dice := rand.New(rand.NewPCG(716, round))
		accounts := []domain.Account{holds("checking", domain.TypeChecking, usd(5000))}
		for _, id := range []string{"a", "b", "c"}[:1+dice.IntN(3)] {
			codes := []string{"USD", "EUR", "VND", "VND", "CHF"}
			limit := dice.Int64N(int64([]int{12, 400, 90_000}[dice.IntN(3)]))
			owed := dice.Int64N(limit + limit/5 + 2)
			if dice.IntN(3) == 0 {
				owed = limit * 3 / 10
			}
			card := owes(id, domain.TypeCreditCard, 0, 0, 0)
			card.Currency = codes[dice.IntN(len(codes))]
			card.OpeningBalance, card.MinPayment, card.CreditLimit = money.New(-owed, card.Currency), money.Zero(card.Currency), money.New(limit, card.Currency)
			if dice.IntN(4) == 0 {
				card.CreditLimit.Currency = codes[dice.IntN(len(codes))]
			}
			accounts = append(accounts, card)
		}
		h := household(t, accounts, months(12, 2, 3000, 2000)...)
		if _, err := h.Do(t.Context(), kernel.Command{Name: "test.rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.13, "VND": 0.00004})})
		}}); err != nil {
			t.Fatal(err)
		}
		page := h.page(t)
		cards, err := credit.New(h.Kernel).Page(t.Context(), credit.View{})
		if err != nil {
			t.Fatal(err)
		}
		all, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (*figures.Household, error) {
			return kernelread.Figures(r, figures.MonthOf(kerneltest.Now), "")
		})
		if err != nil {
			t.Fatal(err)
		}
		studio, err := all.Value("credit_utilization")
		missing := studio.Missing
		if err != nil {
			missing = all.Lacks("credit_utilization")
		}
		if !slices.Equal(missing, cards.Answer.Missing) {
			t.Errorf("round %d: Studio leaves out %v and Credit %v", round, missing, cards.Answer.Missing)
		}
		if len(missing) > 0 {
			unpriced++
		}
		if page.Cards == nil {
			unlimited++
			if cards.Answer.Percent != 0 || err == nil && studio.String() != "0" {
				t.Errorf("round %d: no card counts on Health; Credit says %d%% and Studio %v", round, cards.Answer.Percent, studio)
			}
			continue
		}
		hundredths, failed := studio.Hundredths()
		if err != nil || failed != nil || page.Cards.Percent != cards.Answer.Percent*100 || hundredths != int64(page.Cards.Percent) {
			t.Errorf("round %d: Health says %d hundredths, Credit %d%% and Studio %v, %v, for %+v", round, page.Cards.Percent, cards.Answer.Percent, studio, err, accounts[1:])
		}
		if (page.Cards.Short == nil) != (page.Cards.Percent <= 30_00) || page.Cards.Short != nil && !page.Cards.Short.IsPositive() {
			t.Errorf("round %d: %d hundredths are used and %v is too much", round, page.Cards.Percent, page.Cards.Short)
		}
		seen[page.Cards.Percent] = true
	}
	if len(seen) < 60 || unpriced < 60 || unlimited < 10 {
		t.Errorf("only %d percentages, %d times without a rate and %d times without a limit", len(seen), unpriced, unlimited)
	}
}
