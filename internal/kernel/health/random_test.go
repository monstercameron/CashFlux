// SPDX-License-Identifier: MIT

package health_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The figure health_score, which a tile on Home or a page of one's own shows, is the score of this
// page, whether every amount has an exchange rate or not. It says that it is not known when the page has no
// score, and names the same currencies. home.page checks that the points add up to the score.
func TestATileShowsTheScoreOfThePage(t *testing.T) {
	scores, without, unpriced, unpaid := map[int]bool{}, 0, 0, 0
	for round := range uint64(200) {
		dice := rand.New(rand.NewPCG(376, round))
		in, out := 1000+dice.Int64N(6000), 500+dice.Int64N(6000)
		accounts := []domain.Account{holds("checking", domain.TypeChecking, usd(dice.Int64N(20_000))), holds("savings", domain.TypeSavings, usd(dice.Int64N(30_000)))}
		if dice.IntN(2) == 0 {
			accounts = append(accounts, owes("visa", domain.TypeCreditCard, -dice.Int64N(5000), dice.Int64N(200), 5000))
		}
		if dice.IntN(2) == 0 {
			accounts = append(accounts, owes("car", domain.TypeLoan, -dice.Int64N(20_000), dice.Int64N(900), 0))
		}
		yen := dice.IntN(4) == 0
		if yen {
			accounts = append(accounts, holds("yen", domain.TypeSavings, money.New(5000, "JPY")))
		}
		moves := months(time.Month(3-dice.IntN(12)), 2, in, out)
		if yen && dice.IntN(3) == 0 { // Somebody is paid in yen.
			for i, one := range moves {
				if one.Amount.IsPositive() {
					moves[i].AccountID, moves[i].Amount = "yen", money.New(one.Amount.Amount, "JPY")
				}
			}
		}
		h := household(t, accounts, moves...)
		if dice.IntN(2) == 0 {
			kerneltest.Seed(t, h.Fixture, kernel.Budgets, domain.Budget{ID: "food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(dice.Int64N(7000))})
		}
		page := h.page(t)
		tile, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (*figures.Household, error) {
			return kernelread.Figures(r, figures.MonthOf(kerneltest.Now), "")
		})
		if err != nil {
			t.Fatal(err)
		}
		score, err := tile.Value("health_score")
		names := score.Missing
		if err != nil {
			names = tile.Lacks("health_score")
		}
		if !slices.Equal(names, page.Missing) {
			t.Errorf("round %d: the page leaves out %v and the tile %v", round, page.Missing, names)
		}
		if len(names) > 0 {
			unpriced++
			if page.Score == nil {
				unpaid++
			}
		}
		switch {
		case page.Score == nil:
			without++
			if err == nil {
				t.Errorf("round %d: the page has no score and the tile says %v", round, score)
			}
		case err != nil || score.String() != fmt.Sprint(page.Score.Points):
			t.Errorf("round %d: the page says %d and the tile %v, %v", round, page.Score.Points, score, err)
		default:
			scores[page.Score.Points] = true
		}
	}
	if len(scores) < 20 || without < 5 || unpriced < 20 || unpaid < 5 {
		t.Errorf("only %d different scores, %d times none, %d times without a rate and %d of those without a score", len(scores), without, unpriced, unpaid)
	}
}
