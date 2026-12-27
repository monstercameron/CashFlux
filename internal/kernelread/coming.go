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
	if !c.paid {
		return repay.LaterPlan(d.asPaid(account), stated, Includes(account), c.first, c.day)
	}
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
	if !c.paid {
		return repay.LaterSummary(d.asPaid(account), stated, Includes(account), c.first, c.day)
	}
	return repay.PassedSummary(d.asPaid(account), stated, Includes(account), c.open, c.day, c.months)
}

// coming says from which payment on a debt is paid.
type coming struct {
	// first is the next payment day, and day the day of the month to count the others from.
	first time.Time
	day   int
	// done says that nothing is left to pay for first. The other fields are only filled in then.
	done bool
	// open is the payment day after first.
	open time.Time
	// paid says that first was paid with payments on the loan itself. Their interest is booked with them, and
	// months is how many months before open have to be charged with the payment of open. Without such a payment,
	// as for one that somebody only marked and for a card, that is the month of first.
	paid   bool
	months int
}

func (d *Debts) coming(account domain.Account) (coming, error) {
	out := coming{}
	var err error
	if out.first, out.day, err = d.next(account); err != nil || account.DueDayOfMonth <= 0 {
		return out, err
	}
	if out.done, err = d.Done(account, out.first); err != nil || !out.done {
		return out, err
	}
	out.open = bills.NextDue(out.day, out.first.AddDate(0, 0, 1))
	if out.months, out.paid, err = d.paidAhead(account, out.open); err != nil || !out.paid {
		return out, err
	}
	payments, err := d.Payments(account)
	if err != nil {
		return out, err
	}
	given, err := payments.PaidFor(out.first)
	out.paid = given.IsPositive()
	return out, err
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
