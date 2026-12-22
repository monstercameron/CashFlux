// SPDX-License-Identifier: MIT

package dashboard

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reports"
)

// month sums up this month so far and compares it with the same days of the month before.
func (f *facts) month() (*Month, error) {
	flow, err := f.flow(f.ledger, f.start, f.end)
	if err != nil {
		return nil, err
	}
	out := &Month{Flow: flow, Before: dateutil.AddMonths(f.start, -1), Difference: money.Zero(f.rates.Base), MoverChange: money.Zero(f.rates.Base)}
	// The 31st has no counterpart in a shorter month, which then counts as a whole.
	sameDay := out.Before.AddDate(0, 0, dateutil.DaysBetween(f.start, f.end))
	if sameDay.After(f.start) {
		sameDay = f.start
	}
	before, err := f.flow(f.ledger, out.Before, sameDay)
	if err != nil {
		return nil, err
	}
	if before.IncomeCount+before.SpendingCount == 0 || !before.Spending.Complete() || !flow.Spending.Complete() {
		return out, nil
	}
	if out.Compared, out.Difference, err = compare(before.Spending.Amount, flow.Spending.Amount); err != nil {
		return nil, err
	}
	return out, f.mover(out, sameDay)
}

// mover finds the main category whose spending changed most.
func (f *facts) mover(out *Month, sameDay time.Time) error {
	now, err := f.byCategory(f.start, f.end)
	if err != nil {
		return err
	}
	before, err := f.byCategory(out.Before, sameDay)
	if err != nil {
		return err
	}
	earlier := map[string]int64{}
	for _, row := range before {
		earlier[row.CategoryID] = row.Amount
	}
	consider := func(categoryID string, then, now int64) error {
		way, change, err := compare(money.New(then, f.rates.Base), money.New(now, f.rates.Base))
		if err != nil || change.Amount <= out.MoverChange.Amount {
			return err
		}
		out.Mover, out.MoverUp, out.MoverChange = f.categoryName(categoryID), way == More, change
		return nil
	}
	for _, row := range now {
		if err := consider(row.CategoryID, earlier[row.CategoryID], row.Amount); err != nil {
			return err
		}
		delete(earlier, row.CategoryID)
	}
	for _, row := range before {
		if _, gone := earlier[row.CategoryID]; gone {
			if err := consider(row.CategoryID, row.Amount, 0); err != nil {
				return err
			}
		}
	}
	return nil
}

// byCategory returns what was spent in [start, end) by main category, largest first.
func (f *facts) byCategory(start, end time.Time) ([]reports.CategorySpend, error) {
	ledger, _ := f.between(f.ledger, start, end)
	rows, err := reports.SpendingByCategoryChecked(ledger, start, end, f.rates)
	if err != nil {
		return nil, err
	}
	return reports.RollUpByParentChecked(rows, f.categories)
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
	now, err := f.position(f.accounts)
	if err != nil {
		return nil, err
	}
	points, _, err := f.history(f.start, months)
	if err != nil {
		return nil, err
	}
	out := &Worth{Own: now.Assets, Owe: now.Debts, Net: now.Net, NoRate: now.NoRate, Since: f.start, Points: points}
	if out.Compared, out.Difference, err = compare(points[len(points)-2].Amount, points[len(points)-1].Amount); err != nil {
		return nil, err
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
