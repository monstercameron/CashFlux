// SPDX-License-Identifier: MIT

package apphost_test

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

// Health, Credit and Studio say the same percentage of the limits, whatever the cards are worth: in a weak currency
// the amounts of a card may round to nothing in dollars, and francs have no exchange rate here.
func TestHealthCreditAndStudioAgreeOnTheLimits(t *testing.T) {
	seen, unpriced, unlimited := map[int]bool{}, 0, 0
	for round := range uint64(300) {
		dice := rand.New(rand.NewPCG(716, round))
		accounts := []domain.Account{{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(5000_00, "USD"), BalanceAsOf: kerneltest.Now}}
		for _, id := range []string{"a", "b", "c"}[:1+dice.IntN(3)] {
			codes := []string{"USD", "EUR", "VND", "VND", "CHF"}
			limit := dice.Int64N(int64([]int{12, 400, 90_000}[dice.IntN(3)]))
			owed := dice.Int64N(limit + limit/5 + 2)
			if dice.IntN(3) == 0 {
				owed = limit * 3 / 10
			}
			code := codes[dice.IntN(len(codes))]
			card := domain.Account{ID: id, Name: id, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: code,
				OpeningBalance: money.New(-owed, code), CreditLimit: money.New(limit, code), BalanceAsOf: kerneltest.Now}
			if dice.IntN(6) == 0 {
				card.Type = domain.TypeLineOfCredit // It is no card on any of the pages.
			}
			if dice.IntN(4) == 0 {
				card.CreditLimit.Currency = codes[dice.IntN(len(codes))]
			}
			accounts = append(accounts, card)
		}
		f := kerneltest.New(t)
		f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.13, "VND": 0.00004})})
		kerneltest.Seed(t, f, kernel.Accounts, accounts...)
		page, err := health.New(f.Kernel).Page(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		cards, err := credit.New(f.Kernel).Page(t.Context(), credit.View{})
		if err != nil {
			t.Fatal(err)
		}
		all, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (*figures.Household, error) {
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
