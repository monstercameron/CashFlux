// SPDX-License-Identifier: MIT

package insights

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/ledger"
)

// baselineMonths is how many full months come before the month that is judged.
const baselineMonths = 3

// Monthly compares each category's spending in today's month with the three months before it and
// returns what stands out, most significant first. A decrease is only reported once nine tenths of
// the month have passed: before that, money not yet spent looks like money saved.
//
// names are category names by id. Spending without a category is reported with an empty name.
func Monthly(spending budgeting.NettedLedger, names map[string]string, today time.Time, rates currency.Rates) ([]Anomaly, error) {
	start, end := dateutil.MonthRange(today)
	bounds := make([]time.Time, 0, baselineMonths+2)
	for i := baselineMonths; i >= 0; i-- {
		bounds = append(bounds, dateutil.AddMonths(start, -i))
	}
	byCategory, err := ledger.CategorySpendSeries(spending, append(bounds, end), rates)
	if err != nil {
		return nil, err
	}
	series := make([]CategorySeries, 0, len(byCategory))
	for id, spent := range byCategory {
		series = append(series, CategorySeries{Category: names[id], CategoryID: id, Spend: spent})
	}
	options := DefaultOptions()
	passed, days := dateutil.DaysBetween(start, today), dateutil.DaysBetween(start, end)
	options.SuppressDecrease = passed*10 < days*9
	return Detect(series, options), nil
}
