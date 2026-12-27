// SPDX-License-Identifier: MIT

package events

import (
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// inBase returns a plan in the base currency, and nil without one or without an exchange rate.
func (b *books) inBase(planned *money.Money) (*money.Money, error) {
	if planned == nil {
		return nil, nil
	}
	sum, err := kernel.NewSummer(b.r)
	if err != nil {
		return nil, err
	}
	if err := sum.Add(*planned); err != nil {
		return nil, err
	}
	whole := sum.Total()
	if !whole.Complete() {
		return nil, nil
	}
	return &whole.Amount, nil
}

// rest returns what an event leaves of its plan, and how much of it is used.
func (b *books) rest(planned *money.Money, net kernel.Total) (left *kernel.Total, used int, err error) {
	whole, err := b.inBase(planned)
	if err != nil || whole == nil {
		return nil, 0, err
	}
	cost, err := costOf(net)
	if err != nil {
		return nil, 0, err
	}
	rest, err := whole.Sub(cost.Amount)
	if err != nil {
		return nil, 0, err
	}
	return &kernel.Total{Amount: rest, Missing: net.Missing}, max(budgeting.PercentSpent(cost.Amount, *whole), 0), nil
}

// plan checks the planned amount of a form. A currency that lost its exchange rate can stay.
func (d Draft) plan(r kernel.Reader, before *money.Money) (*money.Money, error) {
	if d.Planned == nil {
		return nil, nil
	}
	household, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	planned := *d.Planned
	var problems kernel.Problems
	if planned.IsNegative() {
		problems.Add("planned", ProblemPlanned)
	} else if planned.ExceedsMax() {
		problems.Add("planned", ProblemTooLarge)
	}
	rates := household.RatesIn(household.BaseCurrency)
	if _, err := rates.Convert(money.New(1, planned.Currency), rates.Base); planned.Currency == "" || err != nil && (before == nil || before.Currency != planned.Currency) {
		problems.Add("planned", ProblemPlannedCurrency)
	}
	return &planned, problems.Err()
}
