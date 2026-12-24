// SPDX-License-Identifier: MIT

package investments_test

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// What the holdings of an account are worth and the cash beside them are the balance of the account,
// to the cent. When the holdings are worth more, the page gives no cash and names the account.
func TestHoldingsAndCashAreTheBalance(t *testing.T) {
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2})}
	withCash, behind := 0, 0
	for round := range uint64(150) {
		dice := rand.New(rand.NewPCG(364, round))
		f, api := empty(t)
		want := map[string]money.Money{}
		for i := range 1 + dice.IntN(3) {
			opening := money.New(dice.Int64N(2_000_000), []string{"USD", "EUR"}[dice.IntN(2)])
			a := account(fmt.Sprint("a", i), domain.TypeInvestment, opening, on(2025, 1, 10))
			kerneltest.Seed(t, f, kernel.Accounts, a)
			for n := range dice.IntN(5) {
				amount := money.New(dice.Int64N(200_000)-100_000, opening.Currency)
				kerneltest.Seed(t, f, kernel.Transactions, entry(fmt.Sprint(a.ID, "-", n), a.ID, on(2025, 6, 1+n), amount))
				opening.Amount += amount.Amount
			}
			want[a.ID] = opening
			for n := range dice.IntN(5) {
				h := holding(fmt.Sprint(a.ID, "-h", n), a.ID, float64(dice.IntN(1_000_000))/1000, dice.Int64N(500_000), dice.Int64N(3000)) // float: how shares are saved
				h.Currency = []string{opening.Currency, "USD", "EUR"}[dice.IntN(3)]
				kerneltest.Seed(t, f, kernel.Holdings, h)
			}
		}
		p := page(t, api, investments.View{})
		if len(p.Accounts) != len(want) {
			t.Fatalf("round %d: %d of %d accounts", round, len(p.Accounts), len(want))
		}
		named := map[string]bool{}
		for _, b := range p.Behind {
			named[b.AccountID] = true
		}
		for _, a := range p.Accounts {
			balance := want[a.ID]
			if a.Balance != balance {
				t.Errorf("round %d: %s has %v, want %v", round, a.ID, a.Balance, balance)
			}
			sum, held := balance.Amount, false
			for _, row := range a.Rows {
				if row.Value == nil {
					continue // Nobody has entered a price.
				}
				value, err := rates.Convert(*row.Value, balance.Currency)
				if err != nil {
					t.Fatal(err)
				}
				sum, held = sum-value.Amount, held || value.Amount != 0
			}
			switch {
			case sum < 0 && !held: // The account is overdrawn, and there are no holdings to blame.
				if a.Cash != nil || named[a.ID] {
					t.Errorf("round %d: %s is overdrawn by %d: cash %v, named %v", round, a.ID, -sum, a.Cash, named[a.ID])
				}
			case sum < 0:
				behind++
				if a.Cash != nil || !named[a.ID] {
					t.Errorf("round %d: %s holds %d more than its balance: cash %v, named %v", round, a.ID, -sum, a.Cash, named[a.ID])
				}
			case a.Cash == nil || *a.Cash != money.New(sum, balance.Currency) || named[a.ID]:
				t.Errorf("round %d: %s has %v beside its holdings, want %d", round, a.ID, a.Cash, sum)
			default:
				withCash++
			}
		}
	}
	if withCash < 20 || behind < 20 {
		t.Errorf("only %d accounts with cash and %d without", withCash, behind)
	}
}
