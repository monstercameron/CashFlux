// SPDX-License-Identifier: MIT

package rounding

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/savings"
	"github.com/monstercameron/CashFlux/internal/sweep"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// Batch is what the monthly workflow moves on a day, in minor units.
type Batch struct {
	ID     string
	Day    time.Time
	Amount int64
}

// NextRun returns the day on which a monthly transfer is next carried out: today while this month is open, and
// otherwise the first of the next. New round-ups wait for the first whole month, and so does a transfer that is off,
// because turning it on leaves the open month out.
func NextRun(today time.Time, lastPeriod string, waits bool) time.Time {
	if waits || lastPeriod == savings.PeriodKey(today, "monthly") {
		return dateutil.MonthStart(today).AddDate(0, 1, 0)
	}
	return dateutil.CalendarDayUTC(today)
}

// Ahead returns the batches that move what was already bought: last month's change while it waits, and on the first of
// next month what this month has so far. code is the currency of the account that the change comes from.
func Ahead(r kernel.Reader, all []domain.Transaction, p prefs.Prefs, code string, units currency.Units, today time.Time) ([]Batch, error) {
	if !p.RoundUpEnabled {
		return nil, nil
	}
	left, err := untaken(r, all)
	if err != nil {
		return nil, err
	}
	step := p.RoundUpGranularityMinor
	if step <= 0 {
		step = sweep.Unit(code, units)
	}
	var out []Batch
	next := dateutil.MonthStart(today).AddDate(0, 1, 0)
	for day := NextRun(today, p.RoundUpLastPeriod, p.RoundUpLastPeriod == ""); !day.After(next); day = dateutil.MonthStart(day).AddDate(0, 1, 0) {
		batch := Batch{ID: transfer.MonthlyRoundUp + "|" + savings.PeriodKey(day, "monthly"), Day: day}
		// Change that is too large to add up is not moved.
		if batch.Amount, err = changeOf(left, p.RoundUpFromAccountID, step, lastMonth(day)); err != nil || batch.Amount == 0 || batch.Amount > money.MaxMinor {
			continue
		}
		// It is there already, or somebody took it back, and then it does not come again.
		row := transfer.RowID(batch.ID, "out")
		if before, err := kernelread.WasAdded(r, kernel.Transactions.Table(), row); err != nil {
			return nil, err
		} else if before[row] {
			continue
		}
		if _, there, err := kernel.Get(r, kernel.Transactions, row); err != nil {
			return nil, err
		} else if there {
			continue
		}
		out = append(out, batch)
	}
	return out, nil
}
