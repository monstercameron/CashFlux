// SPDX-License-Identifier: MIT

package household_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

var everybody = []string{"ana", "ben", "cleo"}

// In whatever way accounts are shared, the people and what is shared are the whole net worth.
func TestPeopleAndSharedAreTheWholeNetWorth(t *testing.T) {
	for seed := range uint64(150) {
		random := rand.New(rand.NewPCG(seed, 412))
		h := open(t)
		var want int64
		for i := range 1 + random.IntN(6) {
			amount := usd(random.Int64N(1_000_000) - 300_000)
			owner := append(slices.Clone(everybody), domain.GroupOwnerID)[random.IntN(4)]
			account := asset(fmt.Sprint("a", i), owner, amount)
			if owner != domain.GroupOwnerID && random.IntN(2) == 0 {
				ana := random.IntN(101)
				ben := random.IntN(101 - ana)
				account.OwnershipShares = map[string]int{"ana": ana, "ben": ben, "cleo": 100 - ana - ben}
			}
			want += amount.Amount
			kerneltest.Seed(t, h.Fixture, kernel.Accounts, account)
		}
		page := h.page(t)
		sum := page.Shared.Amount.Amount
		for _, p := range page.People {
			sum += p.Worth.Amount.Amount
		}
		if sum != want || page.Worth.Amount.Amount != want {
			t.Fatalf("seed %d: the parts add up to %d, the household has %v, the accounts hold %d", seed, sum, page.Worth.Amount, want)
		}
	}
}

// In whatever way costs are split and paid: the parts of a cost are its amount, what people owe adds up
// to zero in each currency, and after the suggested payments nobody owes anybody.
func TestCostsAlwaysComeOutEven(t *testing.T) {
	for seed := range uint64(150) {
		random := rand.New(rand.NewPCG(seed, 412))
		h := open(t)
		kerneltest.Seed(t, h.Fixture, kernel.Accounts, asset("abroad", "ana", eur(0))) // so a cost may be in euros
		for i := range 1 + random.IntN(8) {
			draft := anyCost(random, fmt.Sprint("c", i))
			h.split(t, draft)
			details, err := h.Open(t.Context(), draft.ID)
			if err != nil {
				t.Fatal(err)
			}
			_, amounts := parts(details.Cost.Parts)
			var sum int64
			for _, amount := range amounts {
				if amount < 0 {
					t.Fatalf("seed %d: a part below zero: %v", seed, amounts)
				}
				sum += amount
			}
			if sum != draft.Amount.Amount {
				t.Fatalf("seed %d: the parts %v are not %v", seed, amounts, draft.Amount)
			}
			if page := h.page(t); len(page.Payments) > 0 && random.IntN(3) == 0 { // a payment of any amount
				debt := page.Payments[random.IntN(len(page.Payments))]
				amount := money.New(1+random.Int64N(debt.Amount.Amount), debt.Amount.Currency)
				if _, err := h.Pay(t.Context(), household.PaymentDraft{DebtID: debt.ID, Amount: &amount}); err != nil {
					t.Fatalf("seed %d: %v", seed, err)
				}
			}
			adds(t, seed, h.page(t))
		}
		for left := len(h.page(t).Payments); left > 0; left-- {
			page := h.page(t)
			if len(page.Payments) != left {
				t.Fatalf("seed %d: %d payments are left, want %d", seed, len(page.Payments), left)
			}
			if _, err := h.Pay(t.Context(), household.PaymentDraft{DebtID: page.Payments[0].ID}); err != nil {
				t.Fatalf("seed %d: %v", seed, err)
			}
			adds(t, seed, h.page(t))
		}
		for _, balance := range h.page(t).Balances {
			if balance.Standing != household.IsEven || balance.Open.Amount != 0 {
				t.Fatalf("seed %d: after all payments %s stands at %+v", seed, balance.Who.Name, balance)
			}
		}
	}
}

// anyCost is a cost in one of two currencies, which somebody shares who did not pay it.
func anyCost(random *rand.Rand, id string) household.CostDraft {
	currency := []string{"USD", "EUR"}[random.IntN(2)]
	payer := everybody[random.IntN(3)]
	sharedBy := slices.DeleteFunc(slices.Clone(everybody), func(string) bool { return random.IntN(3) == 0 })
	if len(sharedBy) == 0 || len(sharedBy) == 1 && sharedBy[0] == payer {
		sharedBy = everybody
	}
	draft := cost(id, money.New(100+random.Int64N(100_000), currency), payer, sharedBy...)
	if random.IntN(2) == 0 {
		draft.How, draft.Parts = household.ByParts, map[string]*int{}
		for _, person := range sharedBy {
			draft.Parts[person] = ptr(1 + random.IntN(9))
		}
	}
	return draft
}

// adds checks that what is owed is what is due to others, in each currency.
func adds(t *testing.T, seed uint64, page household.Page) {
	t.Helper()
	sums := map[string]int64{}
	for _, balance := range page.Balances {
		switch balance.Standing {
		case household.Owes:
			sums[balance.Open.Currency] -= balance.Open.Amount
		case household.Owed:
			sums[balance.Open.Currency] += balance.Open.Amount
		}
	}
	for currency, sum := range sums {
		if sum != 0 {
			t.Fatalf("seed %d: %s adds up to %d: %+v", seed, currency, sum, page.Balances)
		}
	}
}
