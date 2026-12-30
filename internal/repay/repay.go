// SPDX-License-Identifier: MIT

// Package repay says how one debt is paid off and how each payment on a loan splits into principal,
// interest, and taxes and insurance. The pages for loans, accounts, bills and the plan of all debts
// all ask here so that they name the same next payment, balance and payoff month. The arithmetic of
// a schedule is in payoff.
//
// Two rules govern booked loan interest (Book.FollowAll):
//   - Loans with a due day (DueDayOfMonth > 0) charge one month of interest per due date at that due
//     date's rate, carried by the earliest payment assigned to it by Payments.allocate (interest_due.go).
//   - Loans without a due day (DueDayOfMonth == 0) charge once per calendar month with a payment, on
//     its earliest payment (book.go, follow.go, restate.go).
//
// Taxes and insurance are booked once for each completed due date (included.go, included_follow.go).
package repay

import (
	"slices"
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
	NotStarted   Standing = "notStarted" // owes nothing yet and its start day is after today
	InFavor      Standing = "inFavor"    // more was paid than was owed
)

// StartsLater reports whether account has an origination date strictly after today.
func StartsLater(account domain.Account, today time.Time) bool {
	return !account.OriginationDate.IsZero() && dateutil.CalendarDayUTC(account.OriginationDate).After(dateutil.CalendarDayUTC(today))
}

// Terms are what a debt is paid off with. Amounts are in minor units of the account's currency.
type Terms struct {
	Standing Standing
	// Owed is what is owed, or zero, and Favor what was paid too much.
	Owed, Favor int64
	// Payment goes to the interest and the debt each month. WorkedOut means that nobody recorded
	// one, and that it follows from the payments that are left of the term. The last of them then
	// takes the rest, a little more or a little less.
	Payment   int64
	WorkedOut bool
	// APR is the yearly rate in percent as the account has it, and HasRate whether it has one.
	APR     float64
	HasRate bool
	// Later are the rates that begin after First, by payment from First on. Each payment is charged the
	// rate of its own day, as it is when it is booked.
	Later []payoff.RateStep
	// First is the next payment, and Day the day of the month to count the others from.
	First time.Time
	Day   int
	// MoreMonths is for how many months of interest First is charged besides its own, or -1 when its own is
	// booked already, and Ahead what was paid toward it before, as in payoff.Loan. They make First what is
	// booked when the rest of it is paid (Open).
	MoreMonths int
	Ahead      int64
	// Restated is what the interest that is booked with First differs from that of those months, as in payoff.Loan.
	Restated int64
	booked   bool // Lines say which interest is booked with each
	// Includes are the taxes and insurance that are booked with First, on top of its part of Payment.
	Includes int64
	// Lines are the due dates that are open in the month of First, and On the last of them, as in Open.
	Lines []Line
	On    time.Time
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
	out, _, err := OfSummary(account, stated, includes, Open{Due: first, Day: day})
	return out, err
}

// OfPlan is Of from an open payment on, also returning the schedule without an extra payment when one was worked out.
func OfPlan(account domain.Account, stated, includes int64, open Open) (Terms, payoff.Schedule, error) {
	out, plan, _, err := of(account, stated, includes, open, true)
	return out, plan, err
}

// OfSummary is OfPlan with the payoff summary, without allocating per-month schedule rows.
func OfSummary(account domain.Account, stated, includes int64, open Open) (Terms, payoff.Summary, error) {
	out, _, sum, err := of(account, stated, includes, open, false)
	return out, sum, err
}

func of(account domain.Account, stated, includes int64, open Open, keepRows bool) (Terms, payoff.Schedule, payoff.Summary, error) {
	first, day := open.Due, open.Day
	out := Terms{Standing: Ends, First: first, Day: day, MoreMonths: open.MoreMonths, Ahead: open.Ahead, Includes: open.Includes, Lines: open.Lines, On: open.On}
	at := first
	if account.IsInstallment() && account.DueDayOfMonth > 0 {
		if len(open.Lines) > 0 {
			at = ofDebt(account, open.Lines[0].Day)
		}
	} else if !open.At.IsZero() {
		at = open.At // a late one is charged the rate of the day on which it is paid
	}
	out.APR, out.HasRate = account.RateAPROn(at)
	out.Later = laterRates(account, at, first, day)
	out.Left, out.TermEnds = left(account, first, day)
	out.Payment = max(0, account.MinPayment.Amount-includes)
	switch {
	case stated == 0:
		out.Standing = PaidOff
		return out, payoff.Schedule{}, payoff.Summary{}, nil
	case stated > 0:
		out.Standing, out.Favor = InFavor, stated
		return out, payoff.Schedule{}, payoff.Summary{}, nil
	}
	var err error
	if out.Owed, err = money.Neg(stated); err != nil {
		return Terms{}, payoff.Schedule{}, payoff.Summary{}, err
	}
	if !out.HasRate {
		out.Standing = NeedsRate
		return out, payoff.Schedule{}, payoff.Summary{}, nil
	}
	if out.Restated, err = open.restated(out); err != nil {
		return Terms{}, payoff.Schedule{}, payoff.Summary{}, err
	}
	out.booked = open.Interest != nil
	if account.MinPayment.Amount <= 0 && out.Left > 0 {
		out.WorkedOut = true
		if out.Payment, err = open.levelPayment(out); err != nil {
			return Terms{}, payoff.Schedule{}, payoff.Summary{}, err
		}
	}
	if out.Payment <= 0 {
		out.Standing = NeedsPayment
		return out, payoff.Schedule{}, payoff.Summary{}, nil
	}
	if keepRows {
		plan, err := out.With(0)
		if err != nil {
			return Terms{}, payoff.Schedule{}, payoff.Summary{}, err
		}
		if !plan.Clears {
			out.Standing = Never
		}
		return out, plan, payoff.Summary{}, nil
	}
	sum, err := out.Summary(0)
	if err != nil {
		return Terms{}, payoff.Schedule{}, payoff.Summary{}, err
	}
	if !sum.Clears {
		out.Standing = Never
	}
	return out, payoff.Schedule{}, sum, nil
}

// laterRates returns the rates that begin after the first payment, by the payment that is the first to be
// charged them. One that begins between two payments belongs to the second. at is the day on which the first is paid.
func laterRates(account domain.Account, at, first time.Time, day int) []payoff.RateStep {
	if first.IsZero() {
		return nil
	}
	at, first = dateutil.CalendarDayUTC(at), dateutil.CalendarDayUTC(first)
	apr, _ := account.RateAPROn(at)
	var from []time.Time
	for _, change := range account.RateHistory {
		if on := dateutil.CalendarDayUTC(change.From); on.After(at) {
			from = append(from, on)
		}
	}
	slices.SortFunc(from, time.Time.Compare)
	var out []payoff.RateStep
	for _, on := range from {
		after := max(1, Months(first, on)) // the first one is paid before it
		if payoff.PaymentDate(first, day, after).Before(on) {
			after++
		}
		if next, known := account.RateAPROn(payoff.PaymentDate(first, day, after)); known && next != apr && after < payoff.MaxPaymentMonths {
			apr = next
			out = append(out, payoff.RateStep{Payment: after + 1, APRPercent: next})
		}
	}
	return out
}

// APRAt is the rate of a payment, counted from 1 for First.
func (t Terms) APRAt(payment int) float64 { // float: the rate as the account stores it
	apr := t.APR
	for _, step := range t.Later {
		if step.Payment <= payment {
			apr = step.APRPercent
		}
	}
	return apr
}

// With returns every payment when that much is paid on top each month.
func (t Terms) With(extra int64) (payoff.Schedule, error) {
	return payoff.Amortize(t.loan(extra))
}

func (t Terms) loan(extra int64) payoff.Loan {
	return payoff.Loan{Balance: t.Owed, APRPercent: t.APR, Term: t.Term(), Payment: t.Payment, Extra: extra, First: t.First, On: t.On, DueDay: t.Day,
		Later: t.Later, MoreMonths: t.MoreMonths, Ahead: t.Ahead, Restated: t.Restated}
}

// Summary returns the payoff totals, end date, and balance at term when that much is paid on top
// each month, without allocating per-month schedule rows.
func (t Terms) Summary(extra int64) (payoff.Summary, error) {
	return payoff.Summarize(t.loan(extra), t.Left)
}

// Term is how many payments there are at most, the last of which takes the rest, or zero for a payment
// that somebody recorded: that one is paid until nothing is owed.
func (t Terms) Term() int {
	if !t.WorkedOut {
		return 0
	}
	return min(t.Left, payoff.MaxPaymentMonths)
}

// LastPayment says why the last payment is not the same as the others.
type LastPayment string

// The reasons.
const (
	SameAsOthers LastPayment = ""
	WhatIsLeft   LastPayment = "left"     // somebody recorded the payment, and the last one is what is left
	Rounding     LastPayment = "rounding" // the payment was worked out, and rounding it left a little
	Uneven       LastPayment = "uneven"   // it is worked out, but the term does not come out by rounding alone
)

// Last says why the last payment of a schedule without an extra differs. Uneven is a debt so small, or
// a term so long, that a payment in whole units ends it before its term, or leaves more for the last
// one than rounding explains.
func (t Terms) Last(plan payoff.Schedule) (LastPayment, error) {
	if len(plan.Rows) == 0 {
		return SameAsOthers, nil
	}
	regular := t.Payment
	if len(t.Later) > 0 && t.WorkedOut {
		regular = plan.Final
	}
	differs := plan.Rows[len(plan.Rows)-1].PaymentMinor - regular
	if t.WorkedOut {
		// Only the payments since the last change of the rate were rounded together.
		since := 1
		for _, step := range t.Later {
			if step.Payment <= t.Term() {
				since = max(since, step.Payment)
			}
		}
		most, err := payoff.RoundingAtMost(t.APRAt(since), t.Term()-since+1)
		if err != nil {
			return SameAsOthers, err
		}
		if len(plan.Rows) != t.Term() || max(differs, -differs) > most {
			return Uneven, nil
		}
	}
	switch {
	case differs == 0:
		return SameAsOthers, nil
	case t.WorkedOut:
		return Rounding, nil
	default:
		return WhatIsLeft, nil
	}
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

// WorkOut returns the payment that pays off a balance in a number of months, as a lender does it: the
// exact one, rounded to the nearest unit. The last payment takes the rest. It is always more than the
// first month's interest, and without interest it is rounded up.
func WorkOut(owed int64, apr float64, months int) (int64, error) { // float: the rate as the account stores it; payoff reads it as a decimal number
	return payoff.LevelPayment(owed, apr, min(months, payoff.MaxPaymentMonths))
}

// Interest is what a debt costs in a number of whole months in which nothing was paid, to the nearest
// minor unit. For one month it is what a schedule charges.
func Interest(owed int64, apr float64, months int) (int64, error) { // float: the rate as the account stores it, read as a decimal number
	return InterestAt(owed, slices.Repeat([]float64{apr}, max(0, months)))
}

// InterestAt is Interest for months that have a yearly rate each. It is rounded once, for all of them together.
func InterestAt(owed int64, rates []float64) (int64, error) { // float: the rates as the account stores them, read as decimal numbers
	rate, err := payoff.MonthsAt(rates)
	if err != nil || owed <= 0 {
		return 0, err
	}
	return rate.Of(owed, money.RoundHalfAwayFromZero)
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
