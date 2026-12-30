// SPDX-License-Identifier: MIT

package apphost

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/store"
)

// pausedDebtGoal is a goal of March 1 that pays off some of a debt by a day, and is paused until another one.
func pausedDebtGoal(t *testing.T, debt domain.Account, target int64, by, until time.Time, items ...domain.Recurring) *debtHome {
	t.Helper()
	c := newDebtHome(t, onDay(2026, 3, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), debt}, Recurring: items})
	amount := dollars(target)
	_, err := c.h.Goals.Add(t.Context(), goals.Draft{ID: "g", Name: "Gone", Measure: goals.Money, Currency: "USD", Target: &amount, AccountID: "car", Day: by, OwnerID: goals.Shared})
	c.must(err)
	return c.pauseGoal(until)
}

// $6,000.00 are owed at 24 % a year, 2 % a month, with a payment of $100.00, and are to be gone by August 31. While the goal is
// paused the debt goes on: March adds $120.00 and $100.00 are paid, so $6,020.00 are left for five payments from April on, of
// $1,277.20 each. It asked for $1,247.99, as if nothing were charged in the pause, and $55.02 were left for September.
func TestAPausedGoalForADebtAsksForTheInterestOfThePause(t *testing.T) {
	for _, kind := range []domain.AccountType{domain.TypeCreditCard, domain.TypeLoan} {
		debt := carLoan("car", 6_000_00, 100_00, 24, 15)
		debt.Type = kind
		c := pausedDebtGoal(t, debt, 6_000_00, onDay(2026, 8, 31), onDay(2026, 4, 1))
		if part := c.goal().Part; part == nil || part.Amount != 1_277_20 {
			t.Errorf("%s: it asks for %v from April on, want $1,277.20", kind, part)
		}
		months := c.goalMonths(6).budgets // each less the $100.00 of the bill
		if months[0] != 0 || months[1] != 1_177_20 || months[5] <= 0 || months[6] != 0 {
			t.Errorf("%s: from March to September it asks for %v, want nothing in March and September", kind, months)
		}
	}
}

// The same for debts of any size, rate and length, with taxes, a bill or a goal for a part: the plan ends by the day.
func TestAPausedGoalForADebtEndsByItsDay(t *testing.T) {
	for seed := range uint64(60) {
		r := rand.New(rand.NewPCG(seed, 828))
		owed, wait := 1_000_00+r.Int64N(20_000_00), 1+r.IntN(5)
		months := wait + 1 + r.IntN(6)
		loan := carLoan("car", owed, owed/int64(20+r.IntN(40)), []float64{0, 6.25, 24, 29.9}[r.IntN(4)], 1+r.IntN(28))
		loan.Type = []domain.AccountType{domain.TypeCreditCard, domain.TypeLoan}[r.IntN(2)]
		if loan.Type == domain.TypeLoan && r.IntN(2) == 0 {
			taxes := dollars(loan.MinPayment.Amount / 3)
			loan.PaymentIncludes = &taxes
		}
		var items []domain.Recurring
		if r.IntN(2) == 0 {
			items = append(items, monthlyBill("a", loan.MinPayment.Amount, onDay(2026, 3, loan.DueDayOfMonth)))
		}
		by := onDay(2026, time.Month(4+months), 1).AddDate(0, 0, -1)
		c := pausedDebtGoal(t, loan, owed-int64(r.IntN(2))*owed/3, by, onDay(2026, time.Month(3+wait), 1+r.IntN(28)), items...)
		if asks := c.goalMonths(months + 2).budgets; asks[months+1] != 0 || asks[months+2] != 0 || asks[wait] == 0 {
			t.Errorf("seed %d: a goal of %d months that waits %d asks for %v", seed, months, wait, asks)
		}
	}
}
