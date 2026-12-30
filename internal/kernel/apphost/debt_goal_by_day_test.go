// SPDX-License-Identifier: MIT

package apphost

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// A goal is to pay a loan off by August 31. Whoever pays each month what it asks for owes nothing after August, and never
// has to pay more in a later month than in the first: the interest, taxes and insurance that the app books with a payment
// are part of what is asked. Without them $6,000.00 at 6 % asked for $1,012.52. Six
// of those leave $30.70, and paying what was asked anew each month still left $5.12.
func TestAGoalForALoanPaysItOffByItsDay(t *testing.T) {
	for name, c := range map[string]struct {
		apr, taxes int64
		bill       bool    // a bill of $500.00 on the 15th pays some of it
		parts      []int64 // what is paid at first of what is asked, the rest is paid ten days later
		each       int64
	}{
		"without interest":              {0, 0, false, nil, 1_000_00},
		"at 6 %":                        {6, 0, false, nil, 1_017_57},
		"in two parts":                  {6, 0, false, []int64{20_00, 300_00, 700_00}, 1_017_57},
		"beside its bill":               {6, 0, true, nil, 1_017_57},
		"with $200.00 taxes":            {6, 200_00, true, nil, 1_217_57},
		"with taxes, without a rate":    {0, 200_00, true, nil, 1_200_00},
		"with taxes and no saved bill":  {6, 200_00, false, nil, 1_217_57},
		"with taxes, paid in two parts": {6, 200_00, true, []int64{100_00, 600_00}, 1_217_57},
	} {
		t.Run(name, func(t *testing.T) {
			loan := carLoan("car", 6_000_00, 500_00, float64(c.apr), 15)
			if c.taxes > 0 {
				taxes := dollars(c.taxes)
				loan.PaymentIncludes = &taxes
			}
			set := store.Dataset{Accounts: []domain.Account{checkingOf(), loan}}
			if c.bill {
				set.Recurring = []domain.Recurring{monthlyBill("a", 500_00, onDay(2026, 3, 15))}
			}
			h := newDebtHome(t, onDay(2026, 3, 1), set)
			target := dollars(6_000_00)
			_, err := h.h.Goals.Add(t.Context(), goals.Draft{ID: "g", Name: "Car gone", Measure: goals.Money, Currency: "USD", Target: &target, AccountID: "car", Day: onDay(2026, 8, 31), OwnerID: goals.Shared})
			h.must(err)
			for month := time.March; month <= time.August; month++ {
				h.on(onDay(2026, month, 5))
				goal, err := h.h.Goals.Goal(t.Context(), "g")
				h.must(err)
				asks := goal.Monthly.Amount
				if off := c.each - asks; month < time.August && (off < -1 || off > 1) || off < -1 {
					t.Errorf("in %v it asks for %d, want %d", month, asks, c.each)
				}
				first := asks
				if len(c.parts) > 0 {
					first = c.parts[int(month)%len(c.parts)]
				}
				h.send("chk", "car", dollars(first), onDay(2026, month, 5))
				if first < asks {
					h.on(onDay(2026, month, 15)).send("chk", "car", dollars(asks-first), onDay(2026, month, 15))
				}
			}
			if owed := h.loan("car").Owed; !owed.IsZero() {
				t.Errorf("%v is left after August:\n%s", owed, h.book("car"))
			}
		})
	}
}

// A payment on March 25 is late for March 15 and pays April 15 too, so both due dates' taxes ($400)
// and interest ($60) are booked on March 25. April brings neither then: the goal asks for the same in
// March ($1,217.58), nothing more once that is paid, and in April..August spreads the $3.94 difference
// from charging April's interest before March's principal reduction across the five remaining months.
func TestALatePaymentForTwoDueDatesTakesNothingFromAGoal(t *testing.T) {
	loan, taxes, target := carLoan("car", 6_000_00, 500_00, 6, 15), dollars(200_00), dollars(6_000_00)
	loan.PaymentIncludes = &taxes
	c := newDebtHome(t, onDay(2026, 3, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), loan}, Recurring: []domain.Recurring{monthlyBill("a", 500_00, onDay(2026, 3, 15))}})
	_, err := c.h.Goals.Add(t.Context(), goals.Draft{ID: "g", Name: "Car gone", Measure: goals.Money, Currency: "USD", Target: &target, AccountID: "car", Day: onDay(2026, 8, 31), OwnerID: goals.Shared})
	c.must(err)
	for i, want := range []int64{1_217_58, 1_218_57, 1_218_57, 1_218_57, 1_218_57, 1_218_57} {
		day := onDay(2026, time.March+time.Month(i), 5)
		if i == 0 {
			day = onDay(2026, 3, 25)
		}
		goal := c.on(day).goal()
		if goal.Part == nil || goal.Part.Amount != want {
			t.Errorf("on %s it asks for %v, want %d", day.Format("01-02"), goal.Part, want)
		}
		c.send("chk", "car", *goal.Part, day)
		if again := c.goal(); !again.Needs.IsZero() {
			t.Errorf("on %s it still asks for %v once that is paid", day.Format("01-02"), again.Needs)
		}
	}
	if owed := c.loan("car").Owed; !owed.IsZero() {
		t.Errorf("%v is left after August:\n%s", owed, c.book("car"))
	}
}

// goal is the first goal of the household as the pages read it.
func (c *debtHome) goal() goalplan.Goal {
	c.t.Helper()
	book, err := kernel.Query(c.t.Context(), c.h.Kernel, func(r kernel.Reader) (saving.Book, error) { return saving.Read(r, c.now) })
	c.must(err)
	return book.Goals[0]
}

// The same for loans of any size, rate and length, with taxes or without, paid by a bill that is smaller or larger than what
// the goal asks for, all at once or in parts, in dollars, yen and dinars. The plan of
// the goal comes to the same months.
func TestWhatAGoalAsksForAlwaysPaysTheLoanOff(t *testing.T) {
	for seed := range uint64(60) {
		r := rand.New(rand.NewPCG(seed, 1031))
		code := []string{"USD", "USD", "JPY", "KWD"}[r.IntN(4)]
		in := func(amount int64) money.Money { return money.New(amount, code) }
		owed, months := 1_000_00+r.Int64N(20_000_00), 1+r.IntN(14)
		day := onDay(2026, time.Month(3+months), 1).AddDate(0, 0, -1)
		loan := carLoan("car", owed, owed/int64(2+r.IntN(40)), []float64{0, 3, 6.25, 29.9}[r.IntN(4)], 1+r.IntN(28))
		loan.Currency, loan.OpeningBalance.Currency, loan.MinPayment.Currency = code, code, code
		if r.IntN(2) == 0 {
			taxes := in(loan.MinPayment.Amount / 3)
			loan.PaymentIncludes = &taxes
		}
		from := checkingOf()
		from.Currency, from.OpeningBalance.Currency = code, code
		set := store.Dataset{Accounts: []domain.Account{from, loan}}
		if r.IntN(2) == 0 {
			bill := monthlyBill("a", loan.MinPayment.Amount, onDay(2026, 3, loan.DueDayOfMonth))
			bill.Amount.Currency = code
			set.Recurring = []domain.Recurring{bill}
		}
		h := newDebtHome(t, onDay(2026, 3, 1), set)
		if code != "USD" {
			setRate(t, h.h, code, map[string]string{"JPY": "0.0067", "KWD": "3.25"}[code])
		}
		target := in(owed)
		_, err := h.h.Goals.Add(t.Context(), goals.Draft{ID: "g", Name: "Car gone", Measure: goals.Money, Currency: code, Target: &target, AccountID: "car", Day: day, OwnerID: goals.Shared})
		h.must(err)
		read := func(day time.Time) goalplan.Goal {
			book, err := kernel.Query(t.Context(), h.h.Kernel, func(r kernel.Reader) (saving.Book, error) { return saving.Read(r, day) })
			h.must(err)
			return book.Goals[0]
		}
		for n := range months {
			first := onDay(2026, time.Month(3+n), 1+r.IntN(27))
			h.on(first)
			if h.loan("car").Owed.IsZero() {
				break
			}
			goal, err := h.h.Goals.Goal(t.Context(), "g")
			h.must(err)
			saver, err := read(first).Saver(goal.Monthly.Amount)
			h.must(err)
			if path, reached, err := goalplan.Path(saver); err != nil || !reached || len(path) > months-n {
				t.Errorf("seed %d: on %s it asks for %v, which takes %d months and not %d: %v", seed, first.Format(time.DateOnly), goal.Monthly, len(path), months-n, err)
			}
			asks, part := goal.Monthly.Amount, goal.Monthly.Amount
			if r.IntN(3) == 0 {
				part = 1 + r.Int64N(asks)
			}
			h.send("chk", "car", in(part), first)
			if part < asks { // the rest is what the bills and the goal still ask for, on the day of the second payment
				second := first.AddDate(0, 0, 1+r.IntN(28-first.Day()))
				h.on(second)
				now := read(second)
				rest := now.Needs.Amount + now.Due.Amount
				if rest > 0 {
					h.send("chk", "car", in(rest), second)
				}
			}
		}
		if l := h.loan("car"); !l.Owed.IsZero() {
			t.Fatalf("seed %d: %v of %v is left after %s, %d months, %v %% and %v for taxes:\n%s", seed, l.Owed, target, day.Format(time.DateOnly), months, *loan.InterestRateAPR, loan.PaymentIncludes, h.book("car"))
		}
	}
}
