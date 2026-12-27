// SPDX-License-Identifier: MIT

package dashboard

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

// month sums up this month so far and compares it with the same days of the month before.
func (f *facts) month() (*Month, error) {
	flow, err := f.flow(f.start, f.end)
	if err != nil {
		return nil, err
	}
	out := &Month{Flow: flow, Before: dateutil.AddMonths(f.start, -1), Difference: money.Zero(f.rates.Base), MoverChange: money.Zero(f.rates.Base)}
	// The 31st has no counterpart in a shorter month, which then counts as a whole.
	sameDay := out.Before.AddDate(0, 0, dateutil.DaysBetween(f.start, f.end))
	if sameDay.After(f.start) {
		sameDay = f.start
	}
	before, err := f.flow(out.Before, sameDay)
	if err != nil {
		return nil, err
	}
	// As on Reports, a month that the records do not have from its first day on is no measure.
	if began, ok := f.began(); !ok || began.After(out.Before) || before.IncomeCount+before.SpendingCount == 0 ||
		!before.Spending.Complete() || !flow.Spending.Complete() {
		return out, nil
	}
	if out.Compared, out.Difference, err = compare(before.Spending.Amount, flow.Spending.Amount); err != nil {
		return nil, err
	}
	return out, f.mover(out, sameDay)
}

// mover finds the main category whose spending changed most.
func (f *facts) mover(out *Month, sameDay time.Time) error {
	now, _, err := f.spending(f.start, f.end)
	if err != nil {
		return err
	}
	before, _, err := f.spending(out.Before, sameDay)
	if err != nil {
		return err
	}
	changes, err := lookback.Changes(now, before)
	if err != nil {
		return err
	}
	for _, change := range changes {
		way, by, err := compare(change.Before, change.Amount)
		if err != nil {
			return err
		}
		if by.Amount > out.MoverChange.Amount {
			out.Mover, out.MoverID, out.MoverUp, out.MoverChange = f.categoryName(change.Key), change.Key, way == More, by
		}
	}
	return nil
}

// lastMonths compares what came in with what went out, month by month.
func (f *facts) lastMonths() (*CashFlow, error) {
	months, err := f.cashFlow(f.end)
	if err != nil {
		return nil, err
	}
	out := &CashFlow{Months: months, Difference: money.Zero(f.rates.Base)}
	last := months[len(months)-1]
	if last.IncomeCount+last.SpendingCount == 0 || !last.Net.Complete() {
		return out, nil
	}
	out.Compared, out.Difference, err = compare(last.Spending.Amount, last.Income.Amount)
	return out, err
}

// worth returns net worth now and at the start of the last months.
func (f *facts) worth(months int) (*Worth, error) {
	points, last, over, err := f.course(f.start, months)
	if err != nil {
		return nil, err
	}
	miss, err := balancesheet.MissingThrough(f.accounts, f.all, f.today, f.rates)
	if err != nil {
		return nil, err
	}
	now := f.positionAt(f.accounts, last, miss)
	out := &Worth{Own: now.Assets, Owe: now.Debts, Net: now.Net, Since: f.start, Points: points}
	for _, account := range f.accounts {
		if slices.Contains(over.Accounts, account.ID) {
			out.NoRate = append(out.NoRate, account.Name)
		}
	}
	out.Difference = money.Zero(f.rates.Base)
	if n := len(points); n > 1 && points[n-2].Day.Equal(f.start) {
		if out.Compared, out.Difference, err = compare(points[n-2].Amount, points[n-1].Amount); err != nil {
			return nil, err
		}
	}
	if f.limited {
		household, err := f.position(f.household)
		if err != nil {
			return nil, err
		}
		out.Household = &kernel.Total{Amount: household.Net.Amount, Missing: household.Net.Missing}
	}
	return out, nil
}
