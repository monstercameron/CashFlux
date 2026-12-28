// SPDX-License-Identifier: MIT

package cashflow

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// DefaultTrailingMonths is the standard look-back window for the monthly cash
// baselines. Three whole months smooths a single unusual month without lagging a
// real change in income or spending.
const DefaultTrailingMonths = 3

// Monthly is what came in and was spent in an average month, in the base currency.
type Monthly struct {
	Income, Spending int64
	// Missing lists the currencies, sorted, of income and spending without an exchange rate. With any,
	// neither amount is known, and both are zero.
	Missing []string
}

// Known reports whether every amount has an exchange rate.
func (m Monthly) Known() bool { return len(m.Missing) == 0 }

// TrailingMonthly returns the averages of the last whole calendar months before the month of now that
// the records have, at most as many as asked for and at least one. Without such a month both are zero.
// What counts as income and spending is what ledger.PeriodTotals says, so transfers do not.
func TrailingMonthly(transactions []domain.Transaction, rates currency.Rates, now time.Time, months int) (Monthly, error) {
	first, _ := FirstDay(transactions)
	from, end, found := WholeMonths(first, now, max(months, 1))
	if found == 0 {
		return Monthly{}, nil
	}
	counted, missing := ledger.ConvertibleBetween(transactions, rates, from, end)
	if len(missing) > 0 {
		return Monthly{Missing: missing}, nil
	}
	income, spending, err := ledger.PeriodTotals(counted, from, end, rates)
	if err != nil {
		return Monthly{}, err
	}
	var out Monthly
	if out.Income, err = money.MulDiv(income.Amount, 1, int64(found), money.RoundHalfAwayFromZero); err != nil {
		return Monthly{}, err
	}
	out.Spending, err = money.MulDiv(spending.Amount, 1, int64(found), money.RoundHalfAwayFromZero)
	return out, err
}
