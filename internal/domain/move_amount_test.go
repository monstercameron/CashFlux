// SPDX-License-Identifier: MIT

package domain

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

// The gym cost $45 until December 3 and costs $50 since. The late payment of that day asked for $50 as soon as
// somebody moved it to January 1.
func TestAMovedPaymentCostsTheSame(t *testing.T) {
	on := func(month time.Month, day int) time.Time { return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC) }
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	gym := Recurring{ID: "gym", Amount: usd(-50_00), Cadence: CadenceMonthly, NextDue: on(12, 3), PastAmounts: []PastAmount{{Until: on(12, 3), Amount: usd(-45_00)}}}
	moved := gym.Move(on(12, 3), on(13, 1))
	if got, next := moved.AmountOn(on(12, 3)), moved.AmountOn(on(13, 3)); got != usd(-45_00) || next != usd(-50_00) {
		t.Errorf("the moved payment costs %v and the next %v", got, next)
	}
	// Somebody who changes the amount after the move means the moved payment too.
	later := gym
	later.PastAmounts, later.Amount = nil, usd(-45_00)
	later = later.Move(on(12, 3), on(13, 1))
	dearer := later
	dearer.Amount = usd(-50_00)
	if got := dearer.KeepAmount(later, on(12, 28)).AmountOn(on(12, 3)); got != usd(-50_00) {
		t.Errorf("a new amount before the new day leaves the payment at %v", got)
	}
}

// Whatever was changed before, moving a payment, moving it again and putting it back changes the amount of no payment.
func TestMovesChangeNoAmount(t *testing.T) {
	differ := 0
	for seed := range uint64(2000) {
		roll := rand.New(rand.NewPCG(seed, 1313))
		start := time.Date(2026, time.Month(1+roll.IntN(12)), 1+roll.IntN(28), 0, 0, 0, 0, time.UTC)
		item := Recurring{ID: "r", Amount: money.New(-1-roll.Int64N(90_00), "USD"), NextDue: start,
			Cadence: []RecurringCadence{CadenceWeekly, CadenceBiweekly, CadenceMonthly}[roll.IntN(3)]}
		until := start.AddDate(0, 0, -20)
		for range roll.IntN(5) {
			until = until.AddDate(0, 0, 1+roll.IntN(20))
			item.PastAmounts = append(item.PastAmounts, PastAmount{Until: until, Amount: money.New(-1-roll.Int64N(90_00), "USD")})
		}
		days := []time.Time{item.DueBefore(item.DueBefore(start)), item.DueBefore(start), start, item.DueAfter(start), item.DueAfter(item.DueAfter(start))}
		amounts := func(r Recurring) (out [5]money.Money) {
			for i, day := range days {
				out[i] = r.AmountOn(day)
			}
			return out
		}
		want, from, room := amounts(item), days[1].AddDate(0, 0, 1), int(days[3].Sub(days[1]).Hours()/24)-1
		if want[1] != want[2] || want[2] != want[3] {
			differ++
		}
		for range 3 {
			to := from.AddDate(0, 0, roll.IntN(room))
			if roll.IntN(4) == 0 {
				to = start
			}
			before := len(item.PastAmounts)
			if item = item.Move(start, to); amounts(item) != want || len(item.PastAmounts) > before {
				t.Fatalf("seed %d: moved to %s the payments cost %v, want %v", seed, to.Format(time.DateOnly), amounts(item), want)
			}
		}
	}
	if differ < 500 {
		t.Errorf("only %d items had payments of different amounts", differ)
	}
}
