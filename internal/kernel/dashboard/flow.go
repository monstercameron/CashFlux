// SPDX-License-Identifier: MIT

package dashboard

import (
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/neededrates"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

const cashFlowMonths = neededrates.Months

// before returns the days from start up to, but without, end.
func before(start, end time.Time) lookback.Period {
	return lookback.Period{From: start, To: end.AddDate(0, 0, -1)}
}

// flow adds up income and spending in [start, end).
func (f *facts) flow(start, end time.Time) (Flow, error) {
	sum, err := f.book.Flow(before(start, end))
	if err != nil {
		return Flow{}, err
	}
	total := func(s lookback.Sum) kernel.Total { return kernel.Total{Amount: s.Amount, Missing: s.NoRate} }
	out := Flow{
		Start: start, End: end,
		Income: total(sum.In), Spending: total(sum.Out), Net: total(sum.Kept),
		IncomeCount: sum.In.Count, SpendingCount: sum.Out.Count, Quiet: sum.Kept.Entries == 0,
	}
	out.saved()
	return out, nil
}

// spending returns what was spent in [start, end) by main category, largest first, and the
// currencies without an exchange rate.
func (f *facts) spending(start, end time.Time) (rows []lookback.Row, noRate []string, err error) {
	roots := categorytree.Roots(f.categories)
	all, err := f.book.Rows(before(start, end), lookback.Out, lookback.ByCategory(func(id string) string { return roots[id] }))
	if err != nil {
		return nil, nil, err
	}
	rows = slices.DeleteFunc(slices.Clone(all), func(row lookback.Row) bool { return row.NoRate != "" || row.Amount.IsZero() })
	return rows, lookback.Currencies(all), nil
}

// saved works out the share of income that was kept.
func (f *Flow) saved() {
	if !f.Net.Complete() || f.Income.Amount.Amount <= 0 {
		return
	}
	f.SavedPercent, f.SavedKnown = int64(ledger.SavingsRate(f.Income.Amount.Amount, f.Spending.Amount.Amount)), true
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
	began, ok := f.began()
	if !ok {
		began = f.today
	}
	out := make([]Flow, 0, cashFlowMonths)
	for i := cashFlowMonths - 1; i >= 0; i-- {
		start := dateutil.AddMonths(last, -i)
		if i > 0 && !dateutil.AddMonths(start, 1).After(began) {
			continue // nobody has written down anything about it
		}
		next := dateutil.AddMonths(start, 1)
		if end.Before(next) {
			next = end
		}
		month, err := f.flow(start, next)
		if err != nil {
			return nil, err
		}
		out = append(out, month)
	}
	return out, nil
}

// breakdown splits the period's spending into the largest main categories and the rest.
func (f *facts) breakdown(largest int) (*Breakdown, error) {
	rows, missing, err := f.spending(f.start, f.end)
	if err != nil {
		return nil, err
	}
	out := &Breakdown{Total: kernel.Total{Amount: money.Zero(f.rates.Base), Missing: missing}}
	for _, row := range rows {
		if out.Total.Amount, err = out.Total.Amount.Add(row.Amount); err != nil {
			return nil, err
		}
	}
	if len(rows) == 0 {
		return out, nil
	}
	var roots [][]string
	for i, row := range rows {
		if i <= largest {
			roots = append(roots, nil)
			out.Slices = append(out.Slices, Slice{Name: f.categoryName(row.Key), Amount: money.Zero(f.rates.Base)})
		}
		at := min(i, largest)
		slice := &out.Slices[at]
		if slice.Amount.Amount, err = money.Add(slice.Amount.Amount, row.Amount.Amount); err != nil {
			return nil, err
		}
		roots[at] = append(roots[at], row.Key)
	}
	if len(rows) > largest {
		out.Slices[largest].Name, out.Slices[largest].Rest = "", true
	}
	parts := make([]lookback.Row, len(out.Slices))
	for i, slice := range out.Slices {
		parts[i].Amount = slice.Amount
	}
	percents, err := lookback.Shares(parts, 100)
	if err != nil {
		return nil, err
	}
	for i := range out.Slices {
		if percents != nil {
			out.Slices[i].Percent = int(percents[i])
		}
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
