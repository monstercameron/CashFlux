// SPDX-License-Identifier: MIT

package payoff

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/money"
)

// A plan goes by calendar months. While the payment of one debt is still open in a month in which the others are paid,
// that debt begins a month before them (Debt.Starts). So money that a debt sets free reaches the others in the same month
// or later, never before it is there, and making the open payment changes nothing about the months after it.
// formal/lean/CashFlux/PayoffStart.lean proves that no money is lost on the way, and that the plan after the payment is
// the rest of the plan before it.

// waits reports whether the payment of a month of the plan is made already.
func (d *Debt) waits(month int) bool { return month <= d.Starts }

// Target is the place of the debt that an order gives the extra to, or -1 when nothing is owed. As in payMonth the debts
// are compared by what is left of them after the payment of the first month, which some have made already.
func Target(debts []Debt, by Strategy) int {
	place, first := -1, owing{}
	for i, d := range debts {
		if d.Balance <= 0 {
			continue
		}
		one := []owing{{Debt: d}}
		var err error
		if one[0].rate, err = monthlyRate(d.AprPercent); err == nil {
			_, err = accrue(one, 1)
		}
		if err == nil && !d.waits(1) {
			err = one[0].pay(one[0].due(1))
		}
		if err == nil {
			err = one[0].weigh()
		}
		if err != nil {
			return -1 // the plan says what does not fit
		}
		if one[0].Balance > 0 && (place < 0 || by.first(&one[0], &first)) {
			place, first = i, one[0]
		}
	}
	return place
}

// opening is the money of a month in which a debt begins or still waits: the minimums of those that have begun, less
// what was paid ahead on those that begin, and what the month before had no debt for. The extra is not there while it is
// spent already.
func (r *run) opening() (int64, error) {
	budget, err := money.Add(r.budget, r.rest)
	if err != nil {
		return 0, fmt.Errorf("monthly budget: %w", err)
	}
	if r.month <= r.noExtra {
		budget -= r.extra
	}
	for i := range r.all {
		d := &r.all[i]
		switch {
		case d.waits(r.month):
			least, err := d.Least()
			if err != nil {
				return 0, err
			}
			budget -= least
		case r.month == d.Starts+1:
			ahead, err := d.In(d.Ahead)
			if err == nil {
				budget, err = money.Sub(budget, ahead)
			}
			if err != nil {
				return 0, fmt.Errorf("first budget: %w", err)
			}
			budget = max(0, budget)
		}
	}
	least := int64(0) // what the month needs all the same
	for i := range r.active {
		d := &r.active[i]
		if d.Balance == 0 || d.waits(r.month) {
			continue
		}
		takes, err := d.reserved(r.month - d.Starts)
		if err == nil {
			least, err = money.Add(least, takes)
		}
		if err != nil {
			return 0, fmt.Errorf("first minimums: %w", err)
		}
	}
	return max(budget, least), nil
}
