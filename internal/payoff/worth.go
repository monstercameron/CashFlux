// SPDX-License-Identifier: MIT

package payoff

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/money"
)

// A plan can have debts in several currencies. Each is charged and paid in its own, so that it goes down as it does by
// itself, and only the money that debts share is in the currency of the plan. formal/lean/CashFlux/DebtPages.lean
// proves that no month takes more than the budget, that every debt adds up in its own currency, and that a debt by
// itself is the schedule of its loan.

// In returns what an amount of the debt is worth in the money of the plan.
func (d Debt) In(amount int64) (int64, error) {
	if d.Worth.Sign() == 0 {
		return amount, nil
	}
	return d.Worth.Of(amount, money.RoundHalfAwayFromZero)
}

// Least is what the minimum payment of a month is worth in the money of the plan.
func (d Debt) Least() (int64, error) { return d.costs(max(0, d.MinPayment)) }

// costs is In for something that is owed or paid: it is never worth nothing.
func (d *Debt) costs(amount int64) (int64, error) {
	worth, err := d.In(amount)
	if err == nil && amount > 0 {
		worth = max(1, worth)
	}
	return worth, err
}

// buys returns how much of the debt an amount of the plan pays at most.
func (d *Debt) buys(amount int64) (int64, error) {
	if d.Worth.Sign() == 0 {
		return amount, nil
	}
	one, err := money.NewRate(1, 1)
	if err != nil {
		return 0, err
	}
	back, err := one.Div(d.Worth)
	if err != nil {
		return 0, err
	}
	return back.Of(amount, money.RoundTowardZero)
}

// reserved is what the minimum payment of a month takes of the budget. In the first month what was paid ahead is
// off it, each converted by itself, so that a payment that was made changes nothing for the other debts.
func (d *owing) reserved(month int) (int64, error) {
	least, err := d.Least()
	if err != nil || month > 1 {
		return least, err
	}
	ahead, err := d.In(d.Ahead)
	if err != nil {
		return 0, err
	}
	return max(0, least-ahead), nil
}

// takes is what the payment before any extra (due) takes of the budget: all that is reserved for it, less when the debt
// is gone with less, and more when its term ends and all that is owed is due.
func (d *owing) takes(month int) (int64, error) {
	due, least := d.due(month), d.minimum(month)
	if d.Worth.Sign() == 0 {
		return due, nil
	}
	reserved, err := d.reserved(month)
	if err != nil || due == least {
		return reserved, err
	}
	cost, err := d.costs(due)
	if due < least {
		cost = min(cost, reserved)
	}
	return cost, err
}

// extra pays what a debt can take of the money that is left of the budget, and returns the rest. When less than
// one minor unit of the debt is left, nobody gets it.
func (d *owing) extra(budget int64) (rest int64, err error) {
	if d.base <= budget {
		budget -= d.base
		return budget, d.pay(d.Balance)
	}
	most, err := d.buys(budget)
	if err != nil {
		return 0, err
	}
	return 0, d.pay(min(d.Balance, most))
}

// weigh works out what the balance is worth in the plan.
func (d *owing) weigh() (err error) {
	d.base, err = d.costs(d.Balance)
	return err
}

// record keeps a month in the money of the plan, and in that of the debt when it is another one.
func (d *owing) record() error {
	d.row.Left = d.Balance
	if d.Worth.Sign() == 0 {
		d.outcome.Rows = append(d.outcome.Rows, d.row)
		return nil
	}
	d.outcome.own = append(d.outcome.own, d.row)
	row := DebtMonth{Left: d.base}
	var err error
	if row.Interest, err = d.In(d.row.Interest); err != nil {
		return err
	}
	if row.Paid, err = d.costs(d.row.Paid); err != nil {
		return err
	}
	if row.Least, err = d.costs(d.row.Least); err != nil {
		return err
	}
	d.outcome.Rows = append(d.outcome.Rows, row)
	return nil
}

// done returns what a debt cost in all, in the money of the plan.
func (d *owing) done() (out DebtOutcome, err error) {
	out = d.outcome
	if d.Worth.Sign() == 0 {
		return out, nil
	}
	if out.Interest, err = d.In(out.Interest); err == nil {
		out.Paid, err = d.In(out.Paid)
	}
	if err != nil {
		return out, fmt.Errorf("payoff totals: %w", err)
	}
	return out, nil
}

// Own are the Rows in the currency of the debt.
func (o DebtOutcome) Own() []DebtMonth {
	if o.own != nil {
		return o.own
	}
	return o.Rows
}
