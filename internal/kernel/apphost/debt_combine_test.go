// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// owing is a debt in the sum by hand. bps is its rate in hundredths of a percent. last is the payment after which it is over,
// or zero for one that goes on until it is paid.
type owing struct{ owed, least, bps, last int64 }

// costByHand pays debts month by month, each its interest and its least, and with the rest of the money the one with the
// highest rate first. It returns the interest of all of them.
func costByHand(list []owing, budget int64) (interest int64) {
	for month := int64(1); month <= 1200; month++ {
		left := budget
		for i := range list {
			d := &list[i]
			charge := (d.owed*d.bps + 60_000) / 120_000 // a twelfth of the yearly rate, to the nearest cent
			d.owed, interest = d.owed+charge, interest+charge
			pays := min(d.owed, d.least)
			if d.last == month {
				pays = d.owed
			}
			d.owed, left = d.owed-pays, left-pays
		}
		for left > 0 {
			best := -1
			for i, d := range list {
				if d.owed > 0 && (best < 0 || d.bps > list[best].bps || d.bps == list[best].bps && d.owed < list[best].owed) {
					best = i
				}
			}
			if best < 0 {
				return interest
			}
			pays := min(left, list[best].owed)
			list[best].owed, left = list[best].owed-pays, left-pays
		}
	}
	return -1
}

// "Combining debts" compares the plan with one in which a new loan replaces two debts, and says exactly what the sum by
// hand says. The new loan has as many payments as the offer names: its last one takes the cents that rounding the payment left.
// Without that the sum is a few cents off in one household of forty, because the cents wait for a month more.
func TestCombiningDebtsCostsWhatTheSumByHandSays(t *testing.T) {
	for seed := range uint64(150) {
		r := rand.New(rand.NewPCG(seed, 66))
		all, list := []domain.Account{checkingOf()}, []owing(nil)
		budget := int64(0)
		for i := range 3 {
			d := owing{owed: 50_00 + r.Int64N(9_000_00), bps: []int64{450, 990, 1799, 2200, 2999}[r.IntN(5)]}
			d.least = max(25_00, d.owed*d.bps/120_000*(11+r.Int64N(20))/10, d.owed/90)
			list, budget = append(list, d), budget+d.least
			loan := carLoan(fmt.Sprint("d", i), d.owed, d.least, float64(d.bps)/100, 5)
			loan.Name = fmt.Sprint("Debt ", i)
			all = append(all, loan)
		}
		c := newDebtHome(t, onDay(2026, 3, 1), store.Dataset{Accounts: all})
		rate, err := money.NewRate(85, 1000)
		c.must(err)
		count, fee := 12+r.IntN(60), dollars(r.Int64N(3)*75_00)
		got, err := c.h.Debt.Combine(t.Context(), debt.Offer{AccountIDs: []string{"d0", "d1"}, Rate: &rate, Count: &count, Fee: &fee})
		c.must(err)
		loan := owing{owed: list[0].owed + list[1].owed + fee.Amount, least: got.Payment.Amount, bps: 850, last: int64(count)}
		combined := []owing{list[2], loan}
		want := costByHand(combined, max(budget, list[2].least+loan.least)) + fee.Amount - costByHand(list, budget)
		if says := got.Difference.Amount * map[debt.Way]int64{debt.Less: -1, debt.More: 1}[got.Cost]; says != want {
			t.Errorf("seed %d: a loan of %d payments costs %d more, by hand %d", seed, count, says, want)
		}
	}
}
