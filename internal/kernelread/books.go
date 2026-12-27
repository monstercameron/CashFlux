// SPDX-License-Identifier: MIT

package kernelread

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
)

// Books returns what integrity.Run needs to check whether the household's books tie out on a day.
func Books(r kernel.Reader, today time.Time) (integrity.Input, error) {
	household, err := kernel.Settings(r)
	if err != nil {
		return integrity.Input{}, err
	}
	in := integrity.Input{Rates: Rates(household), Today: today}
	raw, _, err := kernel.Value(r, kernel.Values, bills.PaidKey)
	if err != nil {
		return in, err
	}
	if in.Paid, err = bills.Paid(raw); err != nil {
		return in, err
	}
	for _, load := range []func() error{
		into(r, kernel.Accounts, &in.Accounts),
		into(r, kernel.Transactions, &in.Transactions),
		into(r, kernel.Categories, &in.Categories),
		into(r, kernel.Budgets, &in.Budgets),
		into(r, kernel.Recurring, &in.Recurring),
		into(r, kernel.TxnLinks, &in.Links),
	} {
		if err := load(); err != nil {
			return in, err
		}
	}
	if in.Goals, err = goalbook.All(r, today); err != nil {
		return in, err
	}
	return in, nil
}
