// SPDX-License-Identifier: MIT

package debt_test

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/money"
)

// paperDebt is one debt as somebody with a pencil keeps it.
type paperDebt struct {
	id                       string
	owed, interest           int64
	basisPoints, minimum     int64
	months                   int // until it is gone
	paidFirst, interestFirst int64
}

// smallestFirst pays debts month by month: each its minimum, and then all that is left of the money to the one on which the least
// is owed, until that one is gone, and so on. Equal ones go by the higher rate and then by their place.
func smallestFirst(debts []paperDebt, extra int64) (months int, ends bool) {
	budget := extra
	for _, d := range debts {
		budget += d.minimum
	}
	for months = 1; months <= 1200; months++ {
		pool, open := budget, 0
		pay := func(d *paperDebt, amount int64) {
			amount = min(amount, d.owed)
			d.owed, pool = d.owed-amount, pool-amount
			if months == 1 {
				d.paidFirst += amount
			}
		}
		for i := range debts {
			d := &debts[i]
			interest := (d.owed*d.basisPoints + 60000) / 120000
			if months == 1 {
				d.interestFirst = interest
			}
			d.owed, d.interest = d.owed+interest, d.interest+interest
			pay(d, d.minimum)
		}
		for pool > 0 {
			next := -1
			for i, d := range debts {
				if d.owed > 0 && (next < 0 || d.owed < debts[next].owed || d.owed == debts[next].owed && d.basisPoints > debts[next].basisPoints) {
					next = i
				}
			}
			if next < 0 {
				break
			}
			pay(&debts[next], pool)
		}
		for i := range debts {
			if debts[i].owed > 0 {
				open++
			} else if debts[i].months == 0 {
				debts[i].months = months
			}
		}
		if open == 0 {
			return months, true
		}
	}
	return 0, false
}

// Cards and loans with taxes in one plan, the smallest debt first: the page and each debt say what a pencil says.
func TestTheSmallestDebtFirstWithCardsAndLoans(t *testing.T) {
	for seed := range uint64(60) {
		rng := rand.New(rand.NewPCG(seed, 8))
		var accounts []domain.Account
		var paper []paperDebt
		for i := range 2 + rng.IntN(4) {
			d := paperDebt{id: fmt.Sprintf("debt-%d", i), owed: 50_00 + rng.Int64N(9000_00), basisPoints: 25 * rng.Int64N(120)}
			d.minimum = d.owed*d.basisPoints/120000 + 5_00 + rng.Int64N(200_00)
			account := owes(d.id, d.owed, float64(d.basisPoints)/100, d.minimum, 5)
			if rng.IntN(2) == 0 {
				taxes := 1 + rng.Int64N(90_00)
				account.Type, account.MinPayment, account.PaymentIncludes = domain.TypeLoan, usd(d.minimum+taxes), new(usd(taxes))
			}
			accounts, paper = append(accounts, account), append(paper, d)
		}
		extra := rng.Int64N(300_00)
		_, api := household(t, accounts...)
		view := debt.View{Extra: fmt.Sprintf("%d.%02d", extra/100, extra%100), By: debt.ByBalance}
		got, total := page(t, api, view), int64(0)
		months, ends := smallestFirst(paper, extra)
		if !ends {
			t.Fatalf("seed %d: the pencil never ends", seed)
		}
		for _, d := range paper {
			total += d.interest
			one := detail(t, api, d.id, view)
			if one.Interest != usd(d.interest) || !one.Done.Equal(on(2026, 7, 5).AddDate(0, d.months-1, 0)) ||
				one.Next.Amount != usd(d.paidFirst) || one.NextInterest != usd(min(d.interestFirst, d.paidFirst)) {
				t.Errorf("seed %d, %s: %v of interest until %s, first %v with %v; want %d in %d months, first %d with %d", seed, d.id,
					one.Interest, one.Done, one.Next.Amount, one.NextInterest, d.interest, d.months, d.paidFirst, d.interestFirst)
			}
		}
		if order := got.Plan.Orders[1]; order.By != debt.ByBalance || order.Interest != usd(total) || !order.Done.Equal(on(2026, 7, 5).AddDate(0, months-1, 0)) {
			t.Errorf("seed %d: %+v, want %v in %d months", seed, order, money.New(total, "USD"), months)
		}
	}
}
