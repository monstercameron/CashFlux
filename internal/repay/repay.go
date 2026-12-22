// SPDX-License-Identifier: MIT

// Package repay says how one debt is paid off: when the next payment falls, what is paid each month,
// when nothing is owed any more, and what paying more changes. The pages for loans and for the plan of
// all debts both ask here, so that they name the same month. The arithmetic of a schedule is in
// payoff.
package repay

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
)

// Standing says whether a debt ends, or why that is not known.
type Standing string

// The standings.
const (
	Ends  Standing = "ends"
	Never Standing = "never" // the payment does not cover the interest, or a hundred years are not enough
	// NeedsRate and NeedsPayment mean that a detail is missing. A rate of zero is a rate.
	NeedsRate    Standing = "needsRate"
	NeedsPayment Standing = "needsPayment"
	PaidOff      Standing = "paidOff"
	InFavor      Standing = "inFavor" // more was paid than was owed
)

// Terms are what a debt is paid off with. Amounts are in minor units of the account's currency.
type Terms struct {
	Standing Standing
	// Owed is what is owed, or zero, and Favor what was paid too much.
	Owed, Favor int64
	// Payment goes to the interest and the debt each month. WorkedOut means that nobody recorded
	// one, and that it follows from the payments that are left of the term.
	Payment   int64
	WorkedOut bool
	// APR is the yearly rate in percent as the account has it, and HasRate whether it has one.
	APR     float64
	HasRate bool
	// First is the next payment, and Day the day of the month to count the others from.
	First time.Time
	Day   int
	// Left is how many payments of the term are left from First on, or zero when that is not known.
	// TermEnds is the last of them.
	Left     int
	TermEnds time.Time
}

// Of returns the terms of a debt. stated is its balance at the end of today as a person reads it, so
// money owed is negative. includes is the part of the payment that pays for something else, such as
// taxes. first is the next payment day, from Next.
//
// The recorded payment decides. Without one it is worked out from the payments that are left, which
// are known only when the account has both the number of payments and the day of the first one.
func Of(account domain.Account, stated, includes int64, first time.Time, day int) (Terms, error) {
	out := Terms{Standing: Ends, First: first, Day: day}
	out.APR, out.HasRate = account.RateAPR()
	out.Left, out.TermEnds = left(account, first, day)
	out.Payment = max(0, account.MinPayment.Amount-includes)
	switch {
	case stated == 0:
		out.Standing = PaidOff
		return out, nil
	case stated > 0:
		out.Standing, out.Favor = InFavor, stated
		return out, nil
	}
	var err error
	if out.Owed, err = money.Neg(stated); err != nil {
		return Terms{}, err
	}
	if !out.HasRate {
		out.Standing = NeedsRate
		return out, nil
	}
	if account.MinPayment.Amount <= 0 && out.Left > 0 {
		out.WorkedOut = true
		if out.Payment, err = WorkOut(out.Owed, out.APR, out.Left); err != nil {
			return Terms{}, err
		}
	}
	if out.Payment <= 0 {
		out.Standing = NeedsPayment
		return out, nil
	}
	plan, err := out.With(0)
	if err != nil {
		return Terms{}, err
	}
	if !plan.Clears {
		out.Standing = Never
	}
	return out, nil
}

// With returns every payment when that much is paid on top each month.
func (t Terms) With(extra int64) (payoff.Schedule, error) {
	return payoff.Amortize(payoff.Loan{
		Balance: t.Owed, APRPercent: t.APR, Payment: t.Payment, Extra: extra, First: t.First, DueDay: t.Day,
	})
}

// LeftAtTerm returns what is still owed after the last payment of the term, or zero when the debt ends
// by then or the term is not known.
func (t Terms) LeftAtTerm(plan payoff.Schedule) int64 {
	if t.Left <= 0 || t.Owed <= 0 || t.Standing != Ends {
		return 0
	}
	if len(plan.Rows) <= t.Left {
		return 0
	}
	return plan.Rows[t.Left-1].BalanceMinor
}

// WorkOut returns the smallest payment that pays off a balance within a number of months. That is the
// level payment, or a unit beside it, because a schedule rounds the interest of each month.
func WorkOut(owed int64, apr float64, months int) (int64, error) { // float: the rate as the account stores it; payoff reads it as a decimal number
	months = min(months, payoff.MaxPaymentMonths)
	if owed <= 0 || months <= 0 {
		return 0, nil
	}
	payment, err := payoff.LevelPayment(owed, apr, months)
	if err != nil {
		return 0, err
	}
	enough := func(payment int64) (bool, error) {
		plan, err := payoff.Amortize(payoff.Loan{Balance: owed, APRPercent: apr, Payment: payment})
		return err == nil && plan.Clears && len(plan.Rows) <= months, err
	}
	// Paying more never takes longer, so the first change of the answer is the only one.
	ok, err := enough(payment)
	for was := ok; err == nil; {
		if was {
			if ok, err = enough(payment - 1); err != nil || !ok {
				break
			}
			payment--
		} else {
			payment++
			if ok, err = enough(payment); err != nil || ok {
				break
			}
		}
	}
	if err != nil {
		return 0, err
	}
	return payment, nil
}

// Interest is what a debt costs in a number of whole months in which nothing was paid, to the nearest
// minor unit. For one month it is what a schedule charges.
func Interest(owed int64, apr float64, months int) (int64, error) { // float: the rate as the account stores it, read as a decimal number
	yearly, err := money.Percent(apr)
	if err != nil {
		return 0, err
	}
	if owed <= 0 || months <= 0 || yearly.Sign() <= 0 {
		return 0, nil
	}
	part, err := money.NewRate(int64(months), 12)
	if err != nil {
		return 0, err
	}
	return yearly.Mul(part).Of(owed, money.RoundHalfAwayFromZero)
}

// Next returns the first payment day after today and the day of the month to count the ones after it
// from. It is the payment day of the account, else the day of the first payment, else the day of today.
// A loan that starts later has no payment before its first one.
func Next(account domain.Account, today time.Time) (time.Time, int) {
	today = dateutil.CalendarDayUTC(today)
	day := dayOf(account)
	if day == 0 {
		day = today.Day()
	}
	from := today.AddDate(0, 0, 1)
	if start := dateutil.CalendarDayUTC(account.OriginationDate); !account.OriginationDate.IsZero() && start.After(today) {
		from = start
	}
	return bills.NextDue(day, from), day
}

// dayOf is the day of the month a debt is paid on, or zero when nobody said.
func dayOf(account domain.Account) int {
	if account.DueDayOfMonth > 0 {
		return account.DueDayOfMonth
	}
	if !account.OriginationDate.IsZero() {
		return account.OriginationDate.Day()
	}
	return 0
}

// left counts the payments of the term from next on. The first one was in the month of
// OriginationDate, and there is one each month.
func left(account domain.Account, next time.Time, day int) (int, time.Time) {
	start := account.OriginationDate
	if account.TermMonths <= 0 || start.IsZero() {
		return 0, time.Time{}
	}
	made := Months(start, next)
	last := bills.NextDue(day, time.Date(start.Year(), start.Month()+time.Month(account.TermMonths-1), 1, 0, 0, 0, 0, time.UTC))
	return max(0, account.TermMonths-max(0, made)), last
}

// Months is how many calendar months lie between two days: zero within one month, and negative when
// the second one is earlier.
func Months(from, to time.Time) int {
	return (to.Year()-from.Year())*12 + int(to.Month()) - int(from.Month())
}
