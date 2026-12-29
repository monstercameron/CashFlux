// SPDX-License-Identifier: MIT

package budgets

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// calendar says which period of each budget is looked at.
type calendar struct {
	day time.Time
	// now is what the clock on the wall shows, written in UTC as days are, to compare with them. East of Greenwich the
	// moment itself is still on the day before. That one is for what was recorded at a moment.
	now, moment time.Time

	weekStart time.Weekday
	payday    time.Time
	base      string
	rates     currency.Rates
	pooled    bool // the household rolls all leftover income forward
	method    budgeting.Methodology
}

func (s service) view(r kernel.Reader, day time.Time) (calendar, error) {
	now := s.k.Now()
	if tx, ok := r.(*kernel.Tx); ok {
		now = tx.Now()
	}
	// The history of an amount keeps this day, and one that cannot be read again stops every page about budgets.
	if err := kernel.CheckDay("day", day); err != nil {
		return calendar{}, err
	}
	if day.IsZero() {
		day = now
	}
	p, err := kernelread.Preferences(r)
	if err != nil {
		return calendar{}, err
	}
	household, err := kernel.Settings(r)
	if err != nil {
		return calendar{}, err
	}
	return calendar{
		day: dateutil.DayStart(day), now: dateutil.WallClockUTC(now), moment: now, weekStart: p.WeekStartWeekday(), payday: p.PayAnchor(),
		base: household.BaseCurrency, rates: household.RatesIn(household.BaseCurrency),
		pooled: p.BudgetRolloverLeftover, method: budgeting.ParseMethodology(household.BudgetMethodology),
	}, nil
}

// of returns the calendar for one budget: the day in its own period, see budgeting.ViewPeriod.Own. A new amount and a
// new rhythm both hold for this day, and every way to change a budget asks here. It is never before the day looked at.
func (c calendar) of(b domain.Budget) calendar {
	c.day = dateutil.DayStart(c.period().Own(b).Anchor)
	return c
}

// planned returns the calendar for a new amount that a plan of the month gives a budget: its own day or, in the month in
// which it got another rhythm, the first day of that. The days before keep the period and the amount they have.
func (c calendar) planned(b domain.Budget) calendar {
	c.day = budgeting.LatestRhythm(b, c.day, dateutil.AddMonths(dateutil.MonthStart(c.day), 1))
	return c.of(b)
}

// carries reports whether what is left in a budget stays in it, as it is set today.
func (c calendar) carries(b domain.Budget) bool {
	return budgeting.ViewInput{HouseholdMethod: c.method}.Carries(b)
}

// changeCarry lets a budget that did not carry money over until now do so from the period of the day, or from its first period
// when it begins later. One that did stops there, or goes on for another number of periods. What was before that keeps what it
// had. was is the budget before the change, and carried whether it did then.
func (c calendar) changeCarry(b, was domain.Budget, carried bool) (domain.Budget, error) {
	day := c.of(b).day
	if day.Before(b.EffectiveFrom) {
		day = dateutil.DayStart(b.EffectiveFrom)
	}
	nowCarries := c.carries(b)
	saveToSpend := carried && nowCarries &&
		budgeting.DirectionOn(was, day).IsSaving() &&
		!budgeting.DirectionOn(b, day).IsSaving()
	if saveToSpend {
		return budgeting.RestartCarry(b, was, day, c.weekStart, c.payday)
	}
	if carried == nowCarries && (!carried || b.RolloverCapPeriods == was.RolloverCapPeriods) {
		return b, nil
	}
	switch {
	case carried && nowCarries:
		return budgeting.CapCarry(b, was, day, c.weekStart, c.payday), nil
	case carried:
		return budgeting.StopCarry(b, was, day, c.weekStart, c.payday), nil
	}
	return budgeting.StartCarry(b, day, c.weekStart, c.payday)
}

// standing returns the amount of a budget that a new one for the day replaces.
func (c calendar) standing(b domain.Budget) (money.Money, error) {
	return budgeting.StandingAmount(b, c.of(b).day, c.weekStart, c.payday)
}

// newAmount gives a budget another amount from the day on. It is the one way to change an amount for good.
func (c calendar) newAmount(b domain.Budget, amount int64) (domain.Budget, error) {
	return budgeting.NewAmount(b, amount, c.of(b).day, c.now, c.weekStart, c.payday)
}

func (c calendar) period() budgeting.ViewPeriod {
	return budgeting.ViewPeriod{Anchor: c.day, Now: c.now, WeekStart: c.weekStart, PayCycleAnchor: c.payday}
}

// start returns the first day of the period of a budget that is looked at.
func (c calendar) start(b domain.Budget) time.Time {
	start, _ := budgeting.RangeOn(b, c.day, c.weekStart, c.payday)
	return start
}

// rangeOf returns the half-open period [start, end) of a budget that is looked at.
func (c calendar) rangeOf(b domain.Budget) (time.Time, time.Time) {
	return budgeting.RangeOn(b, c.day, c.weekStart, c.payday)
}

// figures loads what evaluating budgets needs.
func (c calendar) figures(r kernel.Reader) (budgeting.ViewInput, error) {
	in, _, err := c.figuresWithBills(r)
	return in, err
}

// figuresWithBills is figures for somebody who asks about the debts as well.
func (c calendar) figuresWithBills(r kernel.Reader) (budgeting.ViewInput, *kernelread.BillsDue, error) {
	transactions, err := kernel.List(r, kernel.Transactions)
	if err != nil {
		return budgeting.ViewInput{}, nil, err
	}
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return budgeting.ViewInput{}, nil, err
	}
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return budgeting.ViewInput{}, nil, err
	}
	categories, err := kernel.List(r, kernel.Categories)
	if err != nil {
		return budgeting.ViewInput{}, nil, err
	}
	recurring, err := kernelread.RecurringWithRemoved(r)
	if err != nil {
		return budgeting.ViewInput{}, nil, err
	}
	ledger := budgeting.WithAccountOwners(budgeting.NewNettedLedgerAsOf(transactions, c.now, links), accounts)
	due := kernelread.ReadBillsDue(r, c.moment, accounts, transactions, recurring)
	matched, err := kernelread.SpreadMatches(r, links, recurring)
	if err != nil {
		return budgeting.ViewInput{}, nil, err
	}
	return budgeting.ViewInput{
		Ledger: &ledger, Transactions: transactions, Accounts: accounts, Categories: categories, Recurring: recurring,
		Rates: c.rates, Base: c.base, PoolRollover: c.pooled, HouseholdMethod: c.method,
		Period: c.period(), StillDue: due.StillDue, Asks: due.Asks, Given: due.Given, Matched: matched, Followed: new(budgeting.Followed),
	}, due, nil
}
