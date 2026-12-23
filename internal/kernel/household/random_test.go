// SPDX-License-Identifier: MIT

package household_test

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// After any costs and payments, the parts of a cost are its amount, what people owe adds up to zero in
// every currency, and the payments the page suggests bring everyone to even.
func TestAnyCostsAreSettled(t *testing.T) {
	people, several := []string{"ana", "ben", "cleo", "dan", "eve"}, 0
	for round := range uint64(60) {
		dice := rand.New(rand.NewPCG(412, round))
		h := open(t)
		kerneltest.Seed(t, h.Fixture, kernel.Members, domain.Member{ID: "dan", Name: "Dan", Order: 4}, domain.Member{ID: "eve", Name: "Eve", Order: 5})
		kerneltest.Seed(t, h.Fixture, kernel.Accounts, asset("euro", "ana", eur(0)))
		for n := range 1 + dice.IntN(10) {
			amount := money.New(100+dice.Int64N(100_000), []string{"USD", "EUR"}[dice.IntN(2)])
			sharing := []string{}
			for _, i := range dice.Perm(5)[:2+dice.IntN(4)] {
				sharing = append(sharing, people[i])
			}
			draft := cost(fmt.Sprint("c", n), amount, people[dice.IntN(5)], sharing...)
			draft.Day = day(time.March, 1+dice.IntN(18))
			if dice.IntN(2) == 0 {
				draft.How, draft.Parts = household.ByParts, map[string]*int{}
				for _, id := range sharing {
					draft.Parts[id] = ptr(1 + dice.IntN(9))
				}
			}
			shares, err := h.Parts(t.Context(), draft)
			if err != nil {
				t.Fatal(err)
			}
			_, amounts := parts(shares)
			for _, part := range amounts {
				amount.Amount -= part
			}
			if amount.Amount != 0 {
				t.Errorf("round %d: the parts of %v are %v", round, draft.Amount, amounts)
			}
			h.split(t, draft)
			if owed := h.page(t).Payments; dice.IntN(3) == 0 && len(owed) > 0 {
				debt := owed[dice.IntN(len(owed))]
				some := money.New(1+dice.Int64N(debt.Amount.Amount), debt.Amount.Currency)
				if _, err := h.Pay(t.Context(), household.PaymentDraft{DebtID: debt.ID, Amount: &some}); err != nil {
					t.Fatal(err)
				}
			}
		}
		page := h.page(t)
		net := map[string]map[string]int64{"USD": {}, "EUR": {}}
		total := map[string]int64{}
		for _, b := range page.Balances {
			amount := b.Open.Amount
			if b.Standing == household.Owes {
				amount = -amount
			}
			net[b.Open.Currency][b.Who.ID] += amount
			total[b.Open.Currency] += amount
		}
		if total["USD"] != 0 || total["EUR"] != 0 {
			t.Errorf("round %d: what people owe adds up to %v", round, total)
		}
		for _, p := range page.Payments {
			net[p.Amount.Currency][p.From.ID] += p.Amount.Amount
			net[p.Amount.Currency][p.To.ID] -= p.Amount.Amount
		}
		for code, left := range net {
			for id, amount := range left {
				if amount != 0 {
					t.Errorf("round %d: after the payments %s is still %d %s from even", round, id, amount, code)
				}
			}
		}
		if len(page.Payments) > 1 {
			several++
		}
		// Making them one after the other leaves nothing to pay.
		for range page.Payments {
			if _, err := h.Pay(t.Context(), household.PaymentDraft{DebtID: h.page(t).Payments[0].ID}); err != nil {
				t.Fatal(err)
			}
		}
		if left := h.page(t); len(left.Payments) != 0 || left.Opening.Case != household.Even {
			t.Errorf("round %d: everything is paid, and the page says %s: %s", round, left.Opening.Case, owes(left.Payments))
		}
	}
	if several < 20 {
		t.Errorf("only %d households had more than one payment to make", several)
	}
}

// What the members have and what belongs to everybody is what the household has.
func TestTheMembersAndEverybodyAreTheHousehold(t *testing.T) {
	people := []string{"ana", "ben", "cleo"}
	for round := range uint64(100) {
		dice := rand.New(rand.NewPCG(413, round))
		h := open(t)
		var want int64
		for n := range 1 + dice.IntN(8) {
			amount := dice.Int64N(2_000_001) - 1_000_000
			account := asset(fmt.Sprint("a", n), []string{"ana", "ben", "cleo", domain.GroupOwnerID}[dice.IntN(4)], usd(amount))
			if dice.IntN(3) == 0 {
				one, two := dice.IntN(101), dice.IntN(3)
				account.OwnershipShares = map[string]int{people[two]: one, people[(two+1)%3]: 100 - one}
			}
			kerneltest.Seed(t, h.Fixture, kernel.Accounts, account)
			want += amount
		}
		page := h.page(t)
		sum := page.Shared.Amount.Amount
		for _, p := range page.People {
			sum += p.Worth.Amount.Amount
		}
		if sum != want || page.Worth.Amount.Amount != want {
			t.Errorf("round %d: the parts are %d and the household %v, want %d", round, sum, page.Worth.Amount, want)
		}
	}
}
