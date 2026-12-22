// SPDX-License-Identifier: MIT

package dashboard

import (
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reports"
)

const cashFlowMonths = 4

// flow adds up income and spending in [start, end).
func (f *facts) flow(ledger budgeting.NettedLedger, start, end time.Time) (Flow, error) {
	income, err := kernel.NewSummer(f.r)
	if err != nil {
		return Flow{}, err
	}
	spending, err := kernel.NewSummer(f.r)
	if err != nil {
		return Flow{}, err
	}
	out := Flow{Start: start, End: end}
	for _, txn := range ledger {
		if txn.IsTransfer() || !txn.CountsInReports() || txn.Amount.IsZero() || !dateutil.InRange(txn.Date, start, end) {
			continue
		}
		side, amount := income, txn.Amount
		if txn.IsExpense() {
			side = spending
			if amount, err = amount.NegChecked(); err != nil {
				return Flow{}, err
			}
			out.SpendingCount++
		} else {
			out.IncomeCount++
		}
		if err := side.Add(amount); err != nil {
			return Flow{}, err
		}
	}
	out.Income, out.Spending = income.Total(), spending.Total()
	if out.Net.Amount, err = out.Income.Amount.Sub(out.Spending.Amount); err != nil {
		return Flow{}, err
	}
	out.Net.Missing = union(out.Income.Missing, out.Spending.Missing)
	out.saved()
	return out, nil
}

// saved works out the share of income that was kept.
func (f *Flow) saved() {
	if !f.Net.Complete() || f.Income.Amount.Amount <= 0 {
		return
	}
	percent, err := money.MulDiv(f.Net.Amount.Amount, 100, f.Income.Amount.Amount, money.RoundTowardZero)
	f.SavedPercent, f.SavedKnown = percent, err == nil
}

// union joins two sorted lists of currencies.
func union(a, b []string) []string {
	if len(a)+len(b) == 0 {
		return nil
	}
	return slices.Compact(slices.Sorted(slices.Values(slices.Concat(a, b))))
}

// cashFlow returns the last months up to the one in view, oldest first. Nothing from the day end on
// is counted.
func (f *facts) cashFlow(end time.Time) ([]Flow, error) {
	last := dateutil.MonthStart(f.anchor())
	out := make([]Flow, 0, cashFlowMonths)
	for i := cashFlowMonths - 1; i >= 0; i-- {
		start := dateutil.AddMonths(last, -i)
		next := dateutil.AddMonths(start, 1)
		if end.Before(next) {
			next = end
		}
		month, err := f.flow(f.ledger, start, next)
		if err != nil {
			return nil, err
		}
		out = append(out, month)
	}
	return out, nil
}

// breakdown splits the period's spending into the largest main categories and the rest.
func (f *facts) breakdown(largest int) (*Breakdown, error) {
	ledger, missing := f.between(f.ledger, f.start, f.end)
	rows, err := reports.SpendingByCategoryChecked(ledger, f.start, f.end, f.rates)
	if err != nil {
		return nil, err
	}
	if rows, err = reports.RollUpByParentChecked(rows, f.categories); err != nil {
		return nil, err
	}
	rows = slices.DeleteFunc(rows, func(row reports.CategorySpend) bool { return row.Amount == 0 })
	total, err := reports.TotalChecked(rows)
	if err != nil {
		return nil, err
	}
	out := &Breakdown{Total: kernel.Total{Amount: money.New(total, f.rates.Base), Missing: missing}}
	if len(rows) == 0 {
		return out, nil
	}
	var roots [][]string
	for i, row := range rows {
		if i <= largest {
			roots = append(roots, nil)
			out.Slices = append(out.Slices, Slice{Name: f.categoryName(row.CategoryID), Amount: money.Zero(f.rates.Base)})
		}
		at := min(i, largest)
		slice := &out.Slices[at]
		if slice.Amount.Amount, err = money.Add(slice.Amount.Amount, row.Amount); err != nil {
			return nil, err
		}
		roots[at] = append(roots[at], row.CategoryID)
	}
	if len(rows) > largest {
		out.Slices[largest].Name, out.Slices[largest].Rest = "", true
	}
	weights := make([]int64, len(out.Slices))
	for i, slice := range out.Slices {
		weights[i] = slice.Amount.Amount
	}
	percents, err := money.Allocate(100, weights)
	if err != nil {
		return nil, err
	}
	for i := range out.Slices {
		out.Slices[i].Percent = int(percents[i])
		out.Slices[i].CategoryIDs = f.withSubcategories(roots[i])
	}
	return out, nil
}

// withSubcategories adds the categories below the given ones.
func (f *facts) withSubcategories(roots []string) []string {
	all := map[string]bool{}
	for _, id := range roots {
		all[id] = true
	}
	maps.Copy(all, categorytree.DescendantsOfAll(f.categories, roots))
	return slices.Sorted(maps.Keys(all))
}
