// SPDX-License-Identifier: MIT

package budgets

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/budgetview"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
)

// month is the calendar month of today: its first day, the day after today, and the day after its last.
func (p picture) month() (first, tomorrow, next time.Time) {
	today := dateutil.DayStart(p.now)
	first = dateutil.MonthStart(today)
	return first, today.AddDate(0, 0, 1), dateutil.AddMonths(first, 1)
}

// arrivals is the money of this month that came into accounts to save it, by account.
type arrivals map[string]money.Money

func (a arrivals) add(accountID string, amount money.Money) (err error) {
	if a[accountID].Currency == "" {
		a[accountID] = money.Zero(amount.Currency)
	}
	a[accountID], err = a[accountID].Add(amount)
	return err
}

// into returns what came into a savings account from the first of the month to today: transfers and income,
// but no correction of its balance and no money back.
func (p picture) into(accountID string) (money.Money, error) {
	first, tomorrow, _ := p.month()
	total := money.Money{}
	for i := range p.figures.Transactions {
		t := &p.figures.Transactions[i]
		if t.AccountID != accountID || !t.Amount.IsPositive() || t.IsBalanceCheckpoint() || t.IsMoneyBack() || !dateutil.InRange(t.Date, first, tomorrow) {
			continue
		}
		if total.Currency == "" {
			total = money.Zero(t.Amount.Currency)
		}
		var err error
		if total, err = total.Add(t.Amount); err != nil {
			return money.Money{}, err
		}
	}
	return total, nil
}

// putAside returns what a saving budget has put aside from the first of the month to today, in the main
// currency, without what went into an account that saves for the same goal: that came in there already. It
// notes in other what went to accounts without a plan of their own.
func (p picture) putAside(v budgeting.ViewBudget, plans []SavingsAccount, other arrivals) (int64, error) {
	first, tomorrow, _ := p.month()
	total := int64(0)
	for _, t := range *p.figures.Ledger {
		if !dateutil.InRange(t.Date, first, tomorrow) {
			continue
		}
		amount, counts, err := budgeting.ContributionChecked(v.Budget, t, func(id string) bool { return v.Covers[id] })
		if err != nil {
			return 0, err
		}
		if !counts || !amount.IsPositive() {
			continue
		}
		plan := slices.IndexFunc(plans, func(a SavingsAccount) bool { return a.ID == t.TransferAccountID && a.Monthly.IsPositive() })
		if plan >= 0 && plans[plan].GoalID == v.Budget.LinkedGoalID {
			continue
		}
		if plan < 0 {
			if err := other.add(t.TransferAccountID, amount); err != nil {
				return 0, err
			}
		}
		there, err := p.rates.Convert(amount, p.base)
		if isRateErr(err) {
			continue
		}
		if err == nil {
			total, err = money.Add(total, there.Amount)
		}
		if err != nil {
			return 0, err
		}
	}
	return total, nil
}

// stillComes returns how much of the saving that is planned for each goal is still to come this month, in the
// main currency: what is planned less what has arrived, and never less than nothing. arrived is what came in,
// by account.
func (p picture) stillComes(plans []SavingsAccount) (comes map[string]int64, arrived arrivals, err error) {
	comes, arrived = map[string]int64{}, arrivals{}
	add := func(goalID string, planned money.Money, came int64) error {
		if goalID == "" || !planned.IsPositive() {
			return nil
		}
		there, err := p.rates.Convert(planned, p.base)
		if isRateErr(err) {
			return nil
		}
		if err == nil {
			comes[goalID], err = money.Add(comes[goalID], there.Amount)
		}
		if err == nil {
			comes[goalID], err = money.Sub(comes[goalID], came)
		}
		return err
	}
	for _, plan := range plans {
		if !plan.Monthly.IsPositive() {
			continue
		}
		in, err := p.into(plan.ID)
		if err != nil {
			return nil, nil, err
		}
		came := money.Zero(p.base)
		if in.IsPositive() {
			if err := arrived.add(plan.ID, in); err != nil {
				return nil, nil, err
			}
			if came, err = p.rates.Convert(in, p.base); err != nil && !isRateErr(err) {
				return nil, nil, err
			}
		}
		if err := add(plan.GoalID, plan.Monthly, came.Amount); err != nil {
			return nil, nil, err
		}
	}
	first, _, next := p.month()
	for _, v := range p.views {
		if !v.Budget.IsSaving() || !v.Valid || v.Budget.TrackingOnly || v.Budget.LinkedGoalID == "" || v.Status.Base.Currency == "" {
			continue
		}
		planned, _, issues := budgetview.SavingWindowPlan([]budgeting.Status{{Budget: v.Budget}}, first, next, p.rates)
		if err := nonRateIssueErr(issues); err != nil {
			return nil, nil, err
		}
		came, err := p.putAside(v, plans, arrived)
		if err == nil {
			err = add(v.Budget.LinkedGoalID, money.New(planned, p.base), came)
		}
		if err != nil {
			return nil, nil, err
		}
	}
	return comes, arrived, nil
}

// waiting lists what of the money that arrived is set aside for no goal: in each account what came in less
// what was set aside there this month, and never more than what no goal has.
func (p picture) waiting(book saving.Book, arrived arrivals) ([]money.Money, error) {
	first, _, _ := p.month()
	var out []money.Money
	for id, amount := range arrived {
		holder, holds := book.Holder(id)
		if !holds || !amount.IsPositive() || len(holder.Room.Missing) > 0 {
			continue
		}
		left, err := p.rates.Convert(amount, holder.Room.Balance.Currency)
		if isRateErr(err) {
			continue
		}
		for _, goal := range book.All {
			for _, c := range goal.Contributions {
				if err == nil && !c.Opening && givenIn(c, id, first) {
					var given money.Money
					if given, err = p.rates.Convert(c.Amount, left.Currency); err == nil {
						left, err = left.Sub(given)
					}
				}
			}
		}
		if err != nil {
			return nil, err
		}
		free, err := holder.Room.Unclaimed()
		if err != nil {
			return nil, err
		}
		if left.Amount = min(left.Amount, free.Amount); left.IsPositive() {
			out = append(out, left)
		}
	}
	return out, nil
}

func givenIn(c domain.GoalContribution, accountID string, first time.Time) bool {
	return c.AccountID == accountID && !dateutil.CalendarDayUTC(c.At).Before(first)
}
