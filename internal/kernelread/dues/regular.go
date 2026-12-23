// SPDX-License-Identifier: MIT

package dues

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recurringview"
)

// Regular is an amount that comes back, by month and by year.
type Regular struct{ Month, Year kernel.Total }

// Regular returns what the items in use bring in and what they and the minimum payments cost, both
// above zero. Each figure is the sum of what the items come to, as Worth has it.
func (b Book) Regular() (in, out Regular, err error) {
	var months, years []Due
	add := func(amount money.Money, cadence domain.RecurringCadence) error {
		month, year, err := b.Worth(amount, cadence)
		months, years = append(months, Due{Amount: amount, Value: month}), append(years, Due{Amount: amount, Value: year})
		return err
	}
	for _, item := range b.Items {
		if !item.Active() {
			continue
		}
		if err := add(item.Amount, item.Cadence); err != nil {
			return in, out, err
		}
	}
	minimums, err := b.Minimums()
	if err != nil {
		return in, out, err
	}
	for _, d := range minimums {
		if err := add(d.Amount, domain.CadenceMonthly); err != nil {
			return in, out, err
		}
	}
	if in.Month, out.Month, err = b.Sums(months); err != nil {
		return in, out, err
	}
	in.Year, out.Year, err = b.Sums(years)
	return in, out, err
}

// Worth returns what an amount that comes back comes to by month and by year in the household's
// currency, with its sign. The year is rounded once and the month is a twelfth of it. Both are nil
// without an exchange rate.
func (b Book) Worth(amount money.Money, cadence domain.RecurringCadence) (month, year *money.Money, err error) {
	exact, err := recurringview.Yearly(amount, cadence)
	if err != nil {
		return nil, nil, err
	}
	if year, err = b.Value(exact); err != nil || year == nil {
		return nil, nil, err
	}
	twelfth, err := recurringview.Monthly(*year)
	return &twelfth, year, err
}

// Minimums returns the first open minimum payment of every debt that has one and that no item pays, with
// the whole minimum: what is left of this month's payment is not what the debt costs by month.
func (b Book) Minimums() ([]Due, error) {
	ahead, err := b.Ahead(b.Today.AddDate(0, 0, Longest))
	if err != nil {
		return nil, err
	}
	var out []Due
	seen := map[string]bool{}
	for _, d := range ahead {
		if d.ItemID == "" && d.DebtID != "" && !seen[d.DebtID] {
			seen[d.DebtID] = true
			if d.Amount, err = b.accounts[d.DebtID].MinPayment.Abs().NegChecked(); err != nil {
				return nil, err
			}
			if d.Value, err = b.Value(d.Amount); err != nil {
				return nil, err
			}
			out = append(out, d)
		}
	}
	return out, nil
}
