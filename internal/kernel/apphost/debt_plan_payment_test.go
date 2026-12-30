// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/store"
)

// ends is when each debt in the plan is paid off by it.
func (c *debtHome) ends() map[string]time.Time {
	c.t.Helper()
	p, err := c.h.Debt.Page(c.t.Context(), debt.View{})
	c.must(err)
	out := map[string]time.Time{"all": p.Answer.Done}
	for _, row := range p.Planned.Rows {
		out[row.AccountID] = row.Done
	}
	return out
}

// The sample household on November 20, with the $320.00 of its student loan of November 5 still open. The next payments of its
// other debts are in December. By hand: the card at 24.99% gets all the money that is free and is paid off by its 67th payment,
// that of June 22, 2032, and what is left of the money of that month goes to the student loan. So the loan cannot end before June
// 2032, whether the $320.00 are paid or not. The plan gave it that money with the 67th payment of the loan, which was the one of
// May 2032 as long as November was open, so paying what was due moved the end from May to June.
func TestALatePaymentDoesNotMoveTheEndOfTheDebtPlan(t *testing.T) {
	const loan = "acct-studentloan"
	due := onDay(2026, 11, 5)
	ds := store.SampleDatasetAt(onDay(2026, 11, 20))
	ds.Transactions = slices.DeleteFunc(ds.Transactions, func(r domain.Transaction) bool {
		return (r.AccountID == loan || r.TransferAccountID == loan) && !r.Date.Before(due)
	})
	for i := range ds.Recurring {
		if ds.Recurring[i].ID == "rec-studentloan" {
			ds.Recurring[i].NextDue, ds.Recurring[i].Autopost, ds.Recurring[i].PaysAccountID = due, false, loan
		}
	}
	c := newDebtHome(t, onDay(2026, 11, 20), ds)
	if next := c.debt(loan).Next; !next.Day.Equal(due) || next.ToPay() != dollars(320_00) {
		t.Fatalf("the example has changed: %+v", next)
	}
	before := c.ends()
	c.send("acct-checking", loan, dollars(320_00), onDay(2026, 11, 20))
	after := c.ends()
	if want := onDay(2032, 6, 5); !before[loan].Equal(want) || !after[loan].Equal(want) {
		t.Errorf("the student loan ends on %v before the payment and on %v after it, want %v", before[loan], after[loan], want)
	}
	for id, day := range before {
		if !after[id].Equal(day) {
			t.Errorf("%s ends on %v before the payment and on %v after it", id, day, after[id])
		}
	}
}

// Households with two or three debts that do what the plan says, up to two weeks before the day or, without an extra, up to 24 days
// after it. No payment moves the end of a debt to a later month, whatever its day, the extra and the order. An extra that is paid
// late is left out: it counts for the next payment (repay.Payments.allocate), so the plan has it only once.
func TestDoingWhatTheDebtPlanSaysNeverMovesAnEndLater(t *testing.T) {
	for seed := range uint64(60) {
		rng := rand.New(rand.NewPCG(seed, 3))
		ds := store.Dataset{Accounts: []domain.Account{checkingOf()}}
		ds.Accounts[0].OpeningBalance = dollars(900_000_00)
		for i := range 2 + rng.IntN(2) {
			a := carLoan(fmt.Sprint("debt", i), int64(2_000_00+rng.IntN(20_000_00)), int64(150_00+rng.IntN(500_00)), float64(rng.IntN(120))/10, 1+rng.IntN(28))
			if rng.IntN(3) == 0 {
				a.Type = domain.TypeCreditCard
			}
			ds.Accounts = append(ds.Accounts, a)
		}
		c := newDebtHome(t, onDay(2026, 1, 1), ds)
		p, err := c.h.Debt.Page(t.Context(), debt.View{})
		c.must(err)
		edit := p.Plan.Edit
		edit.Extra, edit.By = dollars(int64(rng.IntN(3)*75_00)), []debt.Order{debt.ByRate, debt.ByBalance}[rng.IntN(2)]
		if edit != p.Plan.Edit {
			_, err = c.h.Debt.SetPlan(t.Context(), edit)
			c.must(err)
		}
		paid := map[string]bool{}
		for range 9 {
			next, ok := c.earliest()
			if !ok {
				break
			}
			shift := rng.IntN(40) - 15
			if edit.Extra.IsPositive() {
				shift = min(0, shift)
			}
			day := next.Day.AddDate(0, 0, shift)
			if day.Before(c.now) {
				day = dateutil.CalendarDayUTC(c.now)
			}
			c.on(day)
			if next, ok = c.earliest(); !ok {
				break
			}
			if month := dateutil.MonthStart(next.Day); !paid[next.AccountID] && day.Before(month) {
				day = month // the first payment of a loan in an earlier month books the interest of that one too
				c.on(day)
			}
			paid[next.AccountID] = true
			before := c.ends()
			c.send("chk", next.AccountID, next.ToPay(), day)
			after := c.ends()
			if _, left := after[next.AccountID]; !left {
				break // the plan is another one without its smallest payment
			}
			for id, is := range after {
				if was := before[id]; is.After(was) && is.Format("2006-01") != was.Format("2006-01") {
					t.Errorf("household %d on %s: %v for %s due on %s moves the end of %s from %s to %s", seed, day.Format("2006-01-02"), next.ToPay(), next.AccountID,
						next.Day.Format("2006-01-02"), id, was.Format("2006-01-02"), is.Format("2006-01-02"))
				}
			}
		}
	}
}

// The last cent of the payment for July, made in June, moves no end: whether $149.99 or $150.00 of the car loan are paid, the
// visa gets the $125.00 of July and the plan ends in the same months.
func TestTheLastCentOfAPaymentMovesNoEnd(t *testing.T) {
	var ends []map[string]time.Time
	for _, paid := range []int64{149_99, 150_00} {
		car, visa := carLoan("car", 5_000_00, 150_00, 6, 5), carLoan("visa", 1_000_00, 50_00, 24, 5)
		included := dollars(50_00)
		car.PaymentIncludes, visa.Type = &included, domain.TypeCreditCard
		car.BalanceAsOf, visa.BalanceAsOf = onDay(2026, 6, 18), onDay(2026, 6, 18)
		c := newDebtHome(t, onDay(2026, 6, 18), store.Dataset{Accounts: []domain.Account{checkingOf(), car, visa}})
		p, err := c.h.Debt.Page(t.Context(), debt.View{})
		c.must(err)
		edit := p.Plan.Edit
		edit.Extra = dollars(75_00)
		_, err = c.h.Debt.SetPlan(t.Context(), edit)
		c.must(err)
		c.on(onDay(2026, 6, 20)).send("chk", "car", dollars(paid), onDay(2026, 6, 20))
		if next := c.debt("visa").Next; next.Amount != dollars(125_00) || !next.Day.Equal(onDay(2026, 7, 5)) {
			t.Errorf("with %d paid the visa gets %+v", paid, next)
		}
		ends = append(ends, c.ends())
	}
	if !maps.Equal(ends[0], ends[1]) {
		t.Errorf("without the last cent the plan ends on %v, with it on %v", ends[0], ends[1])
	}
}

// earliest is the payment that the plan has first.
func (c *debtHome) earliest() (out debt.Next, ok bool) {
	c.t.Helper()
	p, err := c.h.Debt.Page(c.t.Context(), debt.View{})
	c.must(err)
	for _, row := range p.Planned.Rows {
		if n := row.Next; n.Amount.IsPositive() && !n.Day.IsZero() && (!ok || n.Day.Before(out.Day)) {
			out, ok = n, true
		}
	}
	return out, ok
}
