// SPDX-License-Identifier: MIT

package cashflow

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TypicalMonth is what an average month cost lately.
type TypicalMonth struct {
	Spending money.Money
	// Months is how many whole months the average is made of. With none, Spending says nothing.
	Months int
	// Missing lists the currencies, sorted, of spending that has no exchange rate and is left out.
	Missing []string
}

// Known reports whether there was a month to look at.
func (m TypicalMonth) Known() bool { return m.Months > 0 }

// Typical averages the spending of the last whole months before the month of now, at most the
// number asked for and never months before the first transaction. Pass transactions after refunds.
func Typical(transactions []domain.Transaction, rates currency.Rates, now time.Time, months int) (TypicalMonth, error) {
	out := TypicalMonth{Spending: money.Zero(rates.Base)}
	end := dateutil.MonthStart(now)
	start := end
	for _, txn := range transactions {
		if !txn.Date.IsZero() && txn.Date.Before(start) {
			start = dateutil.MonthStart(txn.Date)
		}
	}
	if earliest := dateutil.AddMonths(end, -months); start.Before(earliest) {
		start = earliest
	}
	for month := start; month.Before(end); month = dateutil.AddMonths(month, 1) {
		out.Months++
	}
	if out.Months == 0 {
		return out, nil
	}
	counted, missing := ledger.ConvertibleBetween(transactions, rates, start, end)
	_, spent, err := ledger.PeriodTotals(counted, start, end, rates)
	if err != nil {
		return TypicalMonth{}, err
	}
	out.Missing = missing
	out.Spending, err = spent.MulDiv(1, int64(out.Months), money.RoundHalfAwayFromZero)
	return out, err
}
