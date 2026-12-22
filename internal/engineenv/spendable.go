// SPDX-License-Identifier: MIT

package engineenv

import (
	"errors"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/safespend"
)

// spendable is what safe_to_spend and idle_cash are made of, in the base currency. Each amount has an
// error of its own, so that one that cannot be known leaves the others usable.
type spendable struct {
	cash, bills, aside, goals, planned                int64
	cashErr, billsErr, asideErr, goalsErr, plannedErr error
}

// spendableOf asks safespend for each part. A late bill is due too: it takes the same cash.
func spendableOf(household safespend.Household, balancesErr error) spendable {
	var out spendable
	cash, err := household.Cash()
	out.cashErr = errors.Join(balancesErr, err)
	if out.cashErr == nil {
		out.cash, out.cashErr = household.CashTotal()
	}
	if out.asideErr = out.cashErr; out.asideErr == nil {
		out.aside, out.asideErr = household.Total("money set aside", household.Aside(cash))
	}
	owed, err := household.Owed()
	if out.billsErr = err; err == nil {
		out.bills, out.billsErr = household.Total("bills", safespend.AmountsOf(owed.All()))
	}
	asked, err := household.Asked()
	if out.goalsErr = err; err == nil {
		out.goals, out.goalsErr = household.Total("goals", asked)
	}
	if out.plannedErr = out.billsErr; out.plannedErr == nil {
		planned, err := household.Planned(owed)
		if out.plannedErr = err; err == nil {
			out.planned, out.plannedErr = household.Total("planned transfers", planned)
		}
	}
	return out
}

// committed is everything that safe_to_spend takes off. It fails when the cash that is left would not
// be a number that can be told.
func (s spendable) committed() (int64, error) {
	if err := errors.Join(s.cashErr, s.billsErr, s.asideErr, s.goalsErr, s.plannedErr); err != nil {
		return 0, err
	}
	total := s.bills
	var err error
	for _, amount := range []int64{s.aside, s.goals, s.planned} {
		if total, err = money.Add(total, amount); err != nil {
			return 0, err
		}
	}
	_, err = money.Sub(s.cash, total)
	return total, err
}

// toBaseFunc returns a function that converts to the base currency of rates, and to zero without a rate.
func toBaseFunc(rates currency.Rates) func(int64, string) int64 {
	return func(amount int64, code string) int64 {
		converted, err := currency.ConvertBetween(amount, code, rates.Base, rates)
		if err != nil {
			return 0
		}
		return converted
	}
}
