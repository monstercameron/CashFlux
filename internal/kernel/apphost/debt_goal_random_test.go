// SPDX-License-Identifier: MIT

package apphost

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// A goal in dollars, yen or dinars is to pay off a loan in another currency or the same one, with interest and taxes or
// without, with bills or without, and is paused for some months or not. While it is paused it asks for nothing. Whoever pays
// what it asks for in every other month owes nothing after its day, but for the smallest coins of both, and it
// asks for nothing more in a month that was paid. The bills go on in a pause. When they are paid, and nothing is charged, the goal asks
// afterwards for what it said that it needs then.
func TestAGoalThatIsPausedOrInAnotherCurrencyPaysTheLoanOff(t *testing.T) {
	worth := map[string]string{"JPY": "0.0067", "KWD": "3.25", "EUR": "1.0937"}
	size := map[string]int64{"USD": 100, "EUR": 100, "JPY": 100, "KWD": 300} // so that every loan is worth a few thousand dollars
	for seed := range uint64(80) {
		r := rand.New(rand.NewPCG(seed, 2063))
		codes := []string{"USD", "EUR", "JPY", "KWD"}
		in, of := codes[r.IntN(4)], codes[r.IntN(4)] // the goal and the loan
		owed, months := (1_000+r.Int64N(20_000))*size[of], 2+r.IntN(12)
		if of == "JPY" {
			owed *= 2
		}
		loan := carLoan("car", owed, owed/int64(2+r.IntN(40)), []float64{0, 0, 6.25, 19.9}[r.IntN(4)], 1+r.IntN(28))
		loan.Currency, loan.OpeningBalance.Currency, loan.MinPayment.Currency = of, of, of
		if r.IntN(3) == 0 {
			taxes := money.New(loan.MinPayment.Amount/3, of)
			loan.PaymentIncludes = &taxes
		}
		from, own := checkingOf(), checkingOf()
		from.Currency, from.OpeningBalance.Currency = in, in
		own.ID, own.Currency, own.OpeningBalance.Currency = "own", of, of
		set := store.Dataset{Accounts: []domain.Account{from, own, loan}}
		billed := r.IntN(2) == 0
		if billed {
			bill := monthlyBill("a", loan.MinPayment.Amount, onDay(2026, 3, loan.DueDayOfMonth))
			bill.Amount.Currency, bill.AccountID = of, "own"
			set.Recurring = []domain.Recurring{bill}
		}
		c := newDebtHome(t, onDay(2026, 3, 1), set)
		for code, is := range worth {
			setRate(t, c.h, code, is)
		}
		target, err := c.rates().Convert(money.New(owed, of), in)
		c.must(err)
		coin, err := c.rates().Convert(money.New(1, of), in) // the smallest one of the loan
		c.must(err)
		coin.Amount++
		day := onDay(2026, time.Month(3+months), 1).AddDate(0, 0, -1)
		_, err = c.h.Goals.Add(t.Context(), goals.Draft{ID: "g", Name: "Car gone", Measure: goals.Money, Currency: in, Target: &target, AccountID: "car", Day: day, OwnerID: goals.Shared})
		c.must(err)
		pause, length := r.IntN(2*months), 1+r.IntN(3)
		length = min(length, months-1-pause) // it has a month left at least
		said, skipped := int64(-1), false    // what it said in the pause, and whether nobody paid a bill in it
		for n := range months {
			on := onDay(2026, time.Month(3+n), 1+r.IntN(27))
			c.on(on)
			if c.loan("car").Owed.IsZero() {
				break
			}
			if n == pause && length > 0 {
				_, err := c.h.Goals.Pause(t.Context(), "g", onDay(2026, time.Month(3+n+length), 1))
				c.must(err)
			}
			goal := c.goal()
			if goal.Paused != (n >= pause && n < pause+length) || goal.Paused && !goal.Needs.IsZero() || goal.Reached() || goal.Part == nil {
				t.Fatalf("seed %d: on %s it is paused: %v, needs %v of %v and is reached: %v", seed, on.Format(time.DateOnly), goal.Paused, goal.Needs, goal.Part, goal.Reached())
			}
			if saver, err := goal.Saver(goal.Part.Amount); err != nil {
				t.Fatal(err)
			} else if path, reached, err := goalplan.Path(saver); err != nil || !reached || len(path) > months-n {
				t.Errorf("seed %d: on %s it takes %v in %d months and not %d: %v", seed, on.Format(time.DateOnly), goal.Part, len(path), months-n, err)
			}
			if saver, err := goal.Saver(goal.Part.Amount); err != nil || goal.AsksNow() && saver.First != goal.Needs.Amount+goal.OthersDue.Amount {
				t.Errorf("seed %d: on %s Goals goes on with %d this month, and Budgets asks for %v: %v", seed, on.Format(time.DateOnly), saver.First, goal.Needs, err)
			}
			if goal.Paused {
				said = goal.Part.Amount
				if goal.Due.IsPositive() && r.IntN(3) > 0 {
					due, err := c.rates().Convert(goal.Due, of)
					c.must(err)
					c.send("own", "car", money.New(max(due.Amount, 1), of), on)
				} else if goal.Due.IsPositive() {
					skipped = true
				}
				continue
			}
			if off := said - goal.Part.Amount; said >= 0 && !skipped && *loan.InterestRateAPR == 0 && loan.PaymentIncludes == nil && max(off, -off) > coin.Amount {
				t.Errorf("seed %d: it said that it needs %d after the pause, and asks for %v", seed, said, goal.Part)
			}
			said = -1
			c.send("chk", "car", *goal.Part, on)
			// When due dates were missed in the pause, the next one of them comes up with taxes of its own.
			if again := c.goal(); again.Needs.Amount > coin.Amount && !again.Due.IsPositive() && !again.Reached() {
				t.Errorf("seed %d: on %s it asked for %v, and for %v once that is paid", seed, on.Format(time.DateOnly), goal.Part, again.Needs)
			}
		}
		left, err := c.rates().Convert(*c.loan("car").Owed, in)
		if c.must(err); left.Amount > coin.Amount {
			t.Errorf("seed %d: %v of %v is left after %s, %d months from %d to %d paused, %v %% and %v for taxes:\n%s", seed, left, target, day.Format(time.DateOnly), months, pause, pause+length,
				*loan.InterestRateAPR, loan.PaymentIncludes, c.book("car"))
		}
	}
}

// rates are those that the household knows today.
func (c *debtHome) rates() currency.Rates {
	c.t.Helper()
	out, err := kernel.Query(c.t.Context(), c.h.Kernel, func(r kernel.Reader) (currency.Rates, error) {
		household, err := kernel.Settings(r)
		return kernelread.Rates(household), err
	})
	c.must(err)
	return out
}
