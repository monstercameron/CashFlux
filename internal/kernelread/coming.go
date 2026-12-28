// SPDX-License-Identifier: MIT

package kernelread

import (
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/payoff"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// Terms returns by which terms a debt is paid off, from the first payment on that is still to be made. That one is
// what is left of it, and is charged what will be booked with it (repay.Household.Opening).
func (d *Debts) Terms(account domain.Account) (repay.Terms, error) {
	out, _, err := d.TermsSummary(account)
	return out, err
}

// TermsPlan is Terms, also returning the schedule without an extra payment when one was worked out.
func (d *Debts) TermsPlan(account domain.Account) (repay.Terms, payoff.Schedule, error) {
	open, err := d.open(account)
	if err != nil {
		return repay.Terms{}, payoff.Schedule{}, err
	}
	stated, _ := d.Stated(account)
	return repay.OfPlan(d.asPaid(account), stated, Includes(account), open)
}

// TermsSummary is Terms, also returning the payoff summary without allocating per-month schedule rows.
func (d *Debts) TermsSummary(account domain.Account) (repay.Terms, payoff.Summary, error) {
	open, err := d.open(account)
	if err != nil {
		return repay.Terms{}, payoff.Summary{}, err
	}
	stated, _ := d.Stated(account)
	return repay.OfSummary(d.asPaid(account), stated, Includes(account), open)
}

// farAhead is how many payment days may be done before their day; after that many the next one is taken as open.
const farAhead = 120

// open returns the first payment of a debt from today on that is still to be made, or the late one that pays it off.
func (d *Debts) open(account domain.Account) (repay.Open, error) {
	due, day, err := d.next(account)
	if err != nil {
		return repay.Open{}, err
	}
	done := 0 // how many payment days before due have nothing left to pay
	for account.DueDayOfMonth > 0 && done < farAhead {
		if paid, err := d.bills.DoneApart(account, due); err != nil {
			return repay.Open{}, err
		} else if !paid {
			break
		}
		due = bills.NextDue(day, due.AddDate(0, 0, 1))
		done++
	}
	if _, known := d.Stated(account); !known {
		return repay.Open{Due: due, Day: day, Includes: Includes(account)}, nil
	}
	each, _ := d.PaidEachMonth(account)
	return d.bills.Opening(account, each, due, day, done)
}
