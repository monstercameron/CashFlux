// SPDX-License-Identifier: MIT

package kernelread

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/payoff"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// Terms returns by which terms a debt is paid off. The first payment is today's when today is its payment
// day and that is not done, else the next one, also when something was paid toward it already. Months that
// were paid before they began are owed with it (repay.Payments.PaidAhead).
func (d *Debts) Terms(account domain.Account) (repay.Terms, error) {
	out, _, err := d.TermsSummary(account)
	return out, err
}

// TermsPlan is Terms, also returning the schedule without an extra payment when one was worked out.
func (d *Debts) TermsPlan(account domain.Account) (repay.Terms, payoff.Schedule, error) {
	stated, _ := d.Stated(account)
	first, day, err := d.next(account)
	if err != nil {
		return repay.Terms{}, payoff.Schedule{}, err
	}
	months, _, err := d.paidAhead(account, first)
	if err != nil {
		return repay.Terms{}, payoff.Schedule{}, err
	}
	return repay.PassedPlan(d.asPaid(account), stated, Includes(account), first, day, months)
}

// TermsSummary is Terms, also returning the payoff summary without allocating per-month schedule rows.
func (d *Debts) TermsSummary(account domain.Account) (repay.Terms, payoff.Summary, error) {
	stated, _ := d.Stated(account)
	first, day, err := d.next(account)
	if err != nil {
		return repay.Terms{}, payoff.Summary{}, err
	}
	months, _, err := d.paidAhead(account, first)
	if err != nil {
		return repay.Terms{}, payoff.Summary{}, err
	}
	return repay.PassedSummary(d.asPaid(account), stated, Includes(account), first, day, months)
}

// Coming is Terms from the first payment on that is not done.
func (d *Debts) Coming(account domain.Account) (repay.Terms, error) {
	out, _, err := d.ComingSummary(account)
	return out, err
}

// ComingPlan is Coming, also returning the schedule without an extra payment when one was worked out.
func (d *Debts) ComingPlan(account domain.Account) (repay.Terms, payoff.Schedule, error) {
	c, err := d.coming(account)
	switch {
	case err != nil:
		return repay.Terms{}, payoff.Schedule{}, err
	case !c.done:
		return d.TermsPlan(account)
	}
	stated, _ := d.Stated(account)
	return repay.PassedPlan(d.asPaid(account), stated, Includes(account), c.open, c.day, c.months)
}

// ComingSummary is Coming, also returning the payoff summary without allocating per-month schedule rows.
func (d *Debts) ComingSummary(account domain.Account) (repay.Terms, payoff.Summary, error) {
	c, err := d.coming(account)
	switch {
	case err != nil:
		return repay.Terms{}, payoff.Summary{}, err
	case !c.done:
		return d.TermsSummary(account)
	}
	stated, _ := d.Stated(account)
	return repay.PassedSummary(d.asPaid(account), stated, Includes(account), c.open, c.day, c.months)
}

// coming says from which payment on a debt is paid.
type coming struct {
	// day is the day of the month to count the payment days from.
	day int
	// done says that nothing is left to pay for the next payment day. The other fields are only filled in then.
	done bool
	// open is the first payment day for which something is left to pay.
	open time.Time
	// months is how many months before open have to be charged with its payment. Interest is booked with payments
	// on the loan itself, so a month that was paid in time or in its own month has none. One that somebody only marked,
	// and one of a card, is charged as if it were paid on its day.
	months int
	// last is the payment day before open, and before how many months before that one have to be charged.
	last   time.Time
	before int
}

// farAhead is how many payment days may be done before their day; after that many the next one is taken as open.
const farAhead = 120

func (d *Debts) coming(account domain.Account) (coming, error) {
	out := coming{}
	var err error
	if out.open, out.day, err = d.next(account); err != nil || account.DueDayOfMonth <= 0 {
		return out, err
	}
	payments, err := d.Payments(account)
	if err != nil {
		return out, err
	}
	if out.months, _, err = d.paidAhead(account, out.open); err != nil {
		return out, err
	}
	marked := 0 // the months of payment days that were done without a payment on the loan
	for range farAhead {
		done, err := d.bills.DoneApart(account, out.open)
		if err != nil || !done {
			return out, err
		}
		given, err := payments.PaidFor(out.open)
		if err != nil {
			return out, err
		}
		out.done, out.last, out.before = true, out.open, out.months
		out.open = bills.NextDue(out.day, out.open.AddDate(0, 0, 1))
		ahead, booked, err := d.paidAhead(account, out.open)
		if err != nil {
			return out, err
		}
		if !booked || !given.IsPositive() {
			marked++
		}
		out.months = ahead + marked
	}
	return out, nil
}

// paidAhead is how many months before the one of a due date had their payment in an earlier month and still
// have to be charged. ok is false for a debt whose interest is not booked with its payments.
func (d *Debts) paidAhead(account domain.Account, open time.Time) (months int, ok bool, err error) {
	if account.DueDayOfMonth <= 0 || !account.IsInstallment() {
		return 0, false, nil
	}
	payments, err := d.Payments(account)
	if err != nil {
		return 0, false, err
	}
	rows := d.Rows(account.ID)
	return payments.PaidAhead(repay.NewBook(account, rows, d.Now), rows, open)
}
