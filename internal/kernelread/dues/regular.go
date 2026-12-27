// SPDX-License-Identifier: MIT

package dues

import (
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recurringview"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// Regular is an amount that comes back, by month and by year.
type Regular struct{ Month, Year kernel.Total }

// Regular returns what the items in use bring in and what they and the minimum payments cost, both
// above zero. Each yearly total is the sum of the items' yearly amounts, and each monthly total is
// a twelfth of that yearly sum, rounded once at the end (docs/adr/0002-money.md, rule 3).
func (b Book) Regular() (in, out Regular, err error) {
	var years []Due
	add := func(amount money.Money, cadence domain.RecurringCadence) error {
		_, year, err := b.Worth(amount, cadence)
		years = append(years, Due{Amount: amount, Value: year})
		return err
	}
	for _, item := range b.Items {
		if !item.Active() || txnclassify.PaysArchived(item, b.Accounts) {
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
	if in.Year, out.Year, err = b.Sums(years); err != nil {
		return in, out, err
	}
	if in.Month, err = monthlyOf(in.Year); err != nil {
		return in, out, err
	}
	out.Month, err = monthlyOf(out.Year)
	return in, out, err
}

func monthlyOf(yearly kernel.Total) (kernel.Total, error) {
	month, err := recurringview.Monthly(yearly.Amount)
	return kernel.Total{Amount: month, Missing: yearly.Missing}, err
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
	to := b.Today.AddDate(0, 0, Longest)
	var list []Due
	if cached, ok := b.ahead[to]; ok {
		list = cached
	} else {
		open, err := bills.Outstanding(b.Accounts, b.Items, b.Settled, b.Today, to, b.Rates)
		if err != nil {
			return nil, err
		}
		if open, err = bills.WithBehind(open, b.Accounts, b.Behind); err != nil {
			return nil, err
		}
		list = make([]Due, 0, len(open))
		for _, bill := range open {
			state := Open
			if bill.DueDate.Before(b.Today) {
				state = stateOf(bill)
			}
			d, err := b.bill(bill, state)
			if err != nil {
				return nil, err
			}
			list = append(list, d)
		}
	}
	var out []Due
	seen := map[string]bool{}
	for _, d := range list {
		if d.ItemID == "" && d.DebtID != "" && !seen[d.DebtID] {
			seen[d.DebtID] = true
			var err error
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
