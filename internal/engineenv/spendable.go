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
	// kept is what stays because the household wants an amount at all times, and committed everything that
	// safe_to_spend takes off. Both need all the others.
	kept, committed int64
	allErr          error
}

// spendableOf asks safespend for each part. A late bill is due too: it takes the same cash.
func spendableOf(household safespend.Household, balancesErr error) spendable {
	var out spendable
	out.cash, out.cashErr = cashOf(household, balancesErr)
	if out.asideErr = out.cashErr; out.asideErr == nil {
		cash, _ := household.Cash() // cashOf has read it without an error
		out.aside, out.asideErr = household.Total("money set aside", household.Aside(cash))
	}
	owed, err := household.Owed()
	if out.billsErr = err; err == nil {
		out.bills, out.billsErr = household.Total("bills", safespend.AmountsOf(owed.All()))
	}
	asked, err := household.Asked(owed)
	if out.goalsErr = err; err == nil {
		out.goals, out.goalsErr = household.Total("goals", asked)
	}
	if out.plannedErr = out.billsErr; out.plannedErr == nil {
		planned, err := household.Planned(owed)
		if out.plannedErr = err; err == nil {
			out.planned, out.plannedErr = household.Total("planned transfers", planned)
		}
	}
	out.allErr = out.judge(household)
	return out
}

// cashOf adds up the cash that can be spent today. It needs every balance.
func cashOf(household safespend.Household, balancesErr error) (int64, error) {
	if balancesErr != nil {
		return 0, balancesErr
	}
	return household.CashTotal()
}

// judge works out what stays, and what is taken off with it.
func (s *spendable) judge(household safespend.Household) error {
	if err := errors.Join(s.cashErr, s.billsErr, s.asideErr, s.goalsErr, s.plannedErr); err != nil {
		return err
	}
	keep, err := household.Wanted()
	if err != nil {
		return err
	}
	got, err := safespend.Parts{Cash: s.cash, Bills: s.bills, Aside: s.aside, Goals: s.goals, Planned: s.planned, Keep: keep}.Judge()
	if err != nil {
		return err
	}
	s.kept = got.Kept
	s.committed, err = money.Sub(s.cash, got.Left)
	return err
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
