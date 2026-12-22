// SPDX-License-Identifier: MIT

package budgets

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

// calendar says which period of each budget is looked at.
type calendar struct {
	day       time.Time
	now       time.Time
	weekStart time.Weekday
	payday    time.Time
	base      string
	rates     currency.Rates
	pooled    bool // the household rolls all leftover income forward
}

func (s service) view(r kernel.Reader, day time.Time) (calendar, error) {
	now := s.k.Now()
	if tx, ok := r.(*kernel.Tx); ok {
		now = tx.Now()
	}
	if day.IsZero() {
		day = now
	}
	raw, _, err := kernel.Value(r, kernel.SettingValues, prefs.StorageKey)
	if err != nil {
		return calendar{}, err
	}
	p, err := prefs.Parse(raw)
	if err != nil {
		return calendar{}, err
	}
	household, err := kernel.Settings(r)
	if err != nil {
		return calendar{}, err
	}
	return calendar{
		day: dateutil.DayStart(day), now: now, weekStart: p.WeekStartWeekday(), payday: p.PayAnchor(),
		base: household.BaseCurrency, rates: currency.Rates{Base: household.BaseCurrency, Rates: household.FXRates},
		pooled: p.BudgetRolloverLeftover,
	}, nil
}

// start returns the first day of the period that is looked at.
func (c calendar) start(p domain.Period) time.Time {
	start, _ := budgeting.PeriodRangeAnchored(p, c.day, c.weekStart, c.payday)
	return start
}

// figures loads what evaluating budgets needs.
func (c calendar) figures(r kernel.Reader) (budgeting.ViewInput, error) {
	transactions, err := kernel.List(r, kernel.Transactions)
	if err != nil {
		return budgeting.ViewInput{}, err
	}
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return budgeting.ViewInput{}, err
	}
	categories, err := kernel.List(r, kernel.Categories)
	if err != nil {
		return budgeting.ViewInput{}, err
	}
	recurring, err := kernel.List(r, kernel.Recurring)
	if err != nil {
		return budgeting.ViewInput{}, err
	}
	ledger := budgeting.NewNettedLedger(transactions, links)
	return budgeting.ViewInput{
		Ledger: &ledger, Transactions: transactions, Categories: categories, Recurring: recurring,
		Rates: c.rates, Base: c.base, PoolRollover: c.pooled,
		Period: budgeting.ViewPeriod{Anchor: c.day, Now: c.now, WeekStart: c.weekStart, PayCycleAnchor: c.payday},
	}, nil
}
