// SPDX-License-Identifier: MIT

package budgets

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/budgetview"
	"github.com/monstercameron/CashFlux/internal/currency"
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

// arrivals is the money of this month that came into accounts to save it.
type arrivals struct {
	rates currency.Rates
	// currencyOf is the currency of each account, and in is what came into it, in that currency.
	currencyOf map[string]string
	in         map[string]money.Money
	// noRate are the currencies of what came in and could not be converted. It is in no amount.
	noRate []string
}

func (p picture) newArrivals() *arrivals {
	a := &arrivals{rates: p.rates, currencyOf: make(map[string]string, len(p.figures.Accounts)), in: map[string]money.Money{}}
	for _, account := range p.figures.Accounts {
		a.currencyOf[account.ID] = account.Currency
	}
	return a
}

// add notes what came into an account. Money can come from accounts in several currencies.
func (a *arrivals) add(accountID string, amount money.Money) error {
	code := cmp.Or(a.currencyOf[accountID], amount.Currency)
	there, err := a.rates.Convert(amount, code)
	if currency.NoRate(err) {
		a.noRate = append(a.noRate, amount.Currency, code)
		return nil
	}
	if err != nil {
		return err
	}
	if a.in[accountID].Currency == "" {
		a.in[accountID] = money.Zero(there.Currency)
	}
	a.in[accountID], err = a.in[accountID].Add(there)
	return err
}

// into notes what came into a savings account from the first of the month to today: transfers and income,
// but no correction of its balance, no non-transfer left out of reports, and no money back (flagged or
// netted through a refund link).
func (p picture) into(accountID string, arrived *arrivals) (money.Money, error) {
	if p.figures.Ledger == nil {
		return arrived.in[accountID], nil
	}
	first, tomorrow, _ := p.month()
	for i := range *p.figures.Ledger {
		t := &(*p.figures.Ledger)[i]
		if t.AccountID != accountID || !t.Amount.IsPositive() || t.OnlyCorrects() || t.IsMoneyBack() ||
			(t.ExcludeFromReports && !t.IsTransfer()) || !dateutil.InRange(t.Date, first, tomorrow) {
			continue
		}
		if err := arrived.add(accountID, t.Amount); err != nil {
			return money.Money{}, err
		}
	}
	return arrived.in[accountID], nil
}

// putAside returns what a saving budget has put aside from the first of the month to today, in the main
// currency, without what went into an account that saves for the same goal: that came in there already. It
// notes in other what went to accounts without a plan of their own.
func (p picture) putAside(v budgeting.ViewBudget, plans []SavingsAccount, other *arrivals) (int64, error) {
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
			came := amount
			if leg, ok := budgeting.ArrivingLeg(t, p.figures.Transactions); ok && amount == t.Amount.Abs() {
				came = leg.Amount
			}
			if err := other.add(t.TransferAccountID, came); err != nil {
				return 0, err
			}
		}
		there, err := p.rates.Convert(amount, p.base)
		if currency.NoRate(err) {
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

// plannedSaving is the saving that is planned for each goal in a month, in the main currency, and comes how much of it
// is still to come this month: less what has arrived.
type plannedSaving struct{ all, comes map[string]int64 }

// stillComes returns the saving that is planned for each goal. arrived is what came in this month, by account.
func (p picture) stillComes(plans []SavingsAccount) (saves plannedSaving, arrived *arrivals, err error) {
	saves, arrived = plannedSaving{all: map[string]int64{}, comes: map[string]int64{}}, p.newArrivals()
	add := func(goalID string, planned money.Money, came int64) error {
		if goalID == "" || !planned.IsPositive() {
			return nil
		}
		there, err := p.rates.Convert(planned, p.base)
		if currency.NoRate(err) {
			return nil
		}
		if err == nil {
			saves.all[goalID], err = money.Add(saves.all[goalID], there.Amount)
		}
		if err == nil {
			saves.comes[goalID], err = money.Add(saves.comes[goalID], there.Amount-came) // came is part of what fits
		}
		return err
	}
	for _, plan := range plans {
		if !plan.Monthly.IsPositive() {
			continue
		}
		in, err := p.into(plan.ID, arrived)
		if err != nil {
			return plannedSaving{}, nil, err
		}
		came := money.Zero(p.base)
		if in.IsPositive() {
			if came, err = p.rates.Convert(in, p.base); err != nil && !currency.NoRate(err) {
				return plannedSaving{}, nil, err
			}
		}
		if err := add(plan.GoalID, plan.Monthly, came.Amount); err != nil {
			return plannedSaving{}, nil, err
		}
	}
	first, _, next := p.month()
	for _, v := range p.views {
		if !v.Budget.IsSaving() || !v.Valid || v.Budget.TrackingOnly || v.Budget.LinkedGoalID == "" || v.Status.Base.Currency == "" {
			continue
		}
		planned, _, issues := budgetview.SavingWindowPlan([]budgeting.Status{{Budget: v.Budget}}, first, next, p.rates)
		if err := nonRateIssueErr(issues); err != nil {
			return plannedSaving{}, nil, err
		}
		came, err := p.putAside(v, plans, arrived)
		if err == nil {
			err = add(v.Budget.LinkedGoalID, money.New(planned, p.base), came)
		}
		if err != nil {
			return plannedSaving{}, nil, err
		}
	}
	return saves, arrived, nil
}

// waiting lists what of the money that arrived is set aside for no goal: in each account what came in less
// what was set aside there this month, and never more than what no goal has. noRate are the currencies that
// keep something out of the list.
func (p picture) waiting(book saving.Book, arrived *arrivals) (list []money.Money, noRate []string, err error) {
	noRate = slices.Clone(arrived.noRate)
	for id, amount := range arrived.in {
		holder, holds := book.Holder(id)
		if !holds || !amount.IsPositive() {
			continue
		}
		if len(holder.Room.Missing) > 0 {
			noRate = append(noRate, holder.Room.Missing...)
			continue
		}
		left, err := p.notGiven(book, id, amount)
		if currency.NoRate(err) {
			noRate = append(noRate, amount.Currency)
			noRate = append(noRate, p.givenCodes(book, id)...)
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		free, err := holder.Room.Unclaimed()
		if err == nil {
			left, err = p.rates.Convert(left, free.Currency)
		}
		if err != nil {
			return nil, nil, err
		}
		if left.Amount = min(left.Amount, free.Amount); left.IsPositive() {
			list = append(list, left)
		}
	}
	return list, noRate, nil
}

// notGiven takes off an amount what was set aside for goals in an account this month.
func (p picture) notGiven(book saving.Book, accountID string, amount money.Money) (money.Money, error) {
	first, _, _ := p.month()
	for _, goal := range book.All {
		for _, c := range goal.Contributions {
			if c.Opening || !givenIn(c, accountID, first) {
				continue
			}
			given, err := p.rates.Convert(c.Amount, amount.Currency)
			if err == nil {
				amount, err = amount.Sub(given)
			}
			if err != nil {
				return money.Money{}, err
			}
		}
	}
	return amount, nil
}

// givenCodes lists the currencies of what was set aside for goals in an account this month.
func (p picture) givenCodes(book saving.Book, accountID string) (codes []string) {
	first, _, _ := p.month()
	for _, goal := range book.All {
		for _, c := range goal.Contributions {
			if givenIn(c, accountID, first) {
				codes = append(codes, c.Amount.Currency)
			}
		}
	}
	return codes
}

func givenIn(c domain.GoalContribution, accountID string, first time.Time) bool {
	return c.AccountID == accountID && !dateutil.CalendarDayUTC(c.At).Before(first)
}
