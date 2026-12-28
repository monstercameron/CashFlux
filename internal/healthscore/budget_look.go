// SPDX-License-Identifier: MIT

package healthscore

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// periodWindow is one [start, end) range of transactions.
type periodWindow struct{ start, end time.Time }

// budgetLook looks at the budgets on one day, which is the anchor of the period of records.View.
type budgetLook struct {
	*gauge
	records Records
	// over reports that the month of that day is over with it.
	over bool
	// shared is nil when only one day is looked at.
	shared  *seriesBudgets
	windows map[periodWindow][]domain.Transaction
	// missing collects the currencies without an exchange rate.
	missing map[string]bool
}

// window returns the refunded transactions in [start, end).
func (l budgetLook) window(start, end time.Time) []domain.Transaction {
	key := periodWindow{start: start, end: end}
	rows, ok := l.windows[key]
	if !ok {
		rows = l.records.Between(start, end)
		l.windows[key] = rows
	}
	return rows
}

// planOf is the plan of a budget that is looked at once. The bills of view are active ones.
func planOf(budget domain.Budget, view budgeting.ViewInput) budgetPlan {
	plan := budgetPlan{budget: budget, cats: view.Categories}
	if len(view.Recurring) > 0 {
		covers := categorytree.DescendantsOfAll(view.Categories, budget.TrackedCategoryIDs())
		plan.smoothed, plan.hasBills = recurringFor(budget, covers, view.Recurring)
	}
	return plan
}

// judge counts one budget as held or over. One that had not begun yet does not count.
func (l budgetLook) judge(plan budgetPlan) {
	budget, in := plan.budget, l.records.View
	at := in.Period.Anchor
	start, end := budgeting.RangeOn(budget, at, in.Period.WeekStart, in.Period.PayCycleAnchor)
	if !budget.EffectiveFrom.IsZero() && start.Before(budget.EffectiveFrom) {
		return
	}
	from, to := l.needed(plan, start, end)
	if l.over && !end.After(at.AddDate(0, 0, 1)) {
		in.Period.Now = end // It was over with that day, so that what it put aside for later bills is gone.
	}
	var rows budgeting.NettedLedger
	if plan.byMonth.covers(from) {
		rows = plan.byMonth.between(from, to)
	} else {
		rows = l.window(from, to)
	}
	in.Categories, in.Transactions, in.Ledger, in.Recurring = plan.cats, rows, &rows, plan.smoothed
	in.Earlier = func(start, end time.Time, keep func(*domain.Transaction) bool) []domain.Transaction {
		return budgeting.EarlierIn(l.records.Between(start, end))(start, end, keep)
	}
	if plan.hasBills && l.shared.transferredOut(from, to, rows) {
		in.Recurring = l.records.View.Recurring // all of them: a transfer to a debt pays one of its bills, and that can be in another budget
	}
	kept := budgeting.EvaluateViewBudget(budget, in)
	switch {
	case !budget.EffectiveFrom.IsZero() && kept.Start.Before(budget.EffectiveFrom):
		return
	case kept.Error != nil && currency.NoRate(kept.Error):
		for _, code := range in.Unrated(kept) {
			l.missing[code] = true
		}
		return
	case kept.Error != nil:
		l.Budgets.fail(kept.Error)
		return
	}
	status := kept.Status.Stands()
	l.Limited++
	if status.State != budgeting.StateOver {
		l.Held++
		return
	}
	over, err := status.Remaining.NegChecked()
	if err == nil {
		over, err = in.Rates.Convert(over, in.Rates.Base)
	}
	l.Budgets.fail(err)
	l.Over = append(l.Over, Amount{ID: budget.ID, Name: budget.Name, Amount: over, Known: true})
}

// needed is the range of the transactions that say how a budget stands in its period from start to end: from
// where it began to carry over, and to the end of the month that is looked at, unless it puts bills aside.
func (l budgetLook) needed(plan budgetPlan, start, end time.Time) (from, to time.Time) {
	period := l.records.View.Period
	if l.records.View.Carries(plan.budget) {
		return rolloverWindowStart(plan.budget, start, period), end
	}
	if len(plan.smoothed) > 0 || !period.Now.After(start) || !period.Now.Before(end) {
		return start, end
	}
	now := dateutil.WallClockUTC(period.Now)
	cutoff := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, start.Location())
	if isMonthStart(start) && !isMonthStart(cutoff) {
		cutoff = dateutil.AddMonths(dateutil.MonthStart(cutoff), 1)
	}
	if cutoff.Before(end) {
		end = cutoff
	}
	return start, end
}

func rolloverWindowStart(budget domain.Budget, start time.Time, vp budgeting.ViewPeriod) time.Time {
	first := budget.RolloverStart
	if first.IsZero() {
		first, _ = budgeting.RangeBefore(budget, start, vp.WeekStart, vp.PayCycleAnchor)
	}
	first, _ = budgeting.RangeOn(budget, first, vp.WeekStart, vp.PayCycleAnchor)
	if first.After(start) {
		first = start
	}
	return first
}
