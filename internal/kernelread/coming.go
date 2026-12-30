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

// open returns the first payment of a debt that is still to be made, see opening, with what the bank of a card charges until then.
func (d *Debts) open(account domain.Account) (repay.Open, error) {
	out, err := d.opening(account)
	if err != nil {
		return out, err
	}
	return d.bills.ChargedByBank(account, out)
}

// opening returns what is left of the oldest open due date of a debt, as Bills has it, or else the next payment day that
// is not done.
func (d *Debts) opening(account domain.Account) (repay.Open, error) {
	_, known := d.Stated(account)
	each, _ := d.PaidEachMonth(account)
	if known {
		if out, asks, err := d.bills.Begin(account, each); err != nil || asks {
			return out, err
		}
	}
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
	if !known {
		return repay.Open{Due: due, Day: day, Includes: Includes(account)}, nil
	}
	return d.bills.Opening(account, each, due, day, done)
}
