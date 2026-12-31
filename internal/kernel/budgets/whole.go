// SPDX-License-Identifier: MIT

package budgets

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/budgetview"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/periodage"
)

// whole looks at all spending budgets as one.
func (p picture) whole(r kernel.Reader, page Page) (*Whole, error) {
	if page.Phase != Current || page.Pool != nil {
		return nil, nil
	}
	var plans []budgeting.Status
	var unknown, bills []string
	for i, v := range p.views {
		switch {
		case v.Budget.IsSaving() || v.Budget.TrackingOnly:
		case !v.Valid:
			unknown = append(unknown, p.figures.Unrated(v)...)
		default:
			plans = append(plans, budgeting.Status{Budget: v.Budget})
			bills = append(bills, p.missingBills(p.views[i])...)
		}
	}
	if len(plans) == 0 {
		return nil, nil
	}
	out := &Whole{Spent: kernel.Total{Missing: page.Spent.Missing}}
	var err error
	if out.Limit, err = p.wholeLimit(r, plans); err != nil {
		return nil, err
	}
	out.Limit.Missing = p.missing(append(unknown, out.Limit.Missing...))
	if out.CushionBase, err = p.wholeCushionBase(plans, out.Limit.Amount); err != nil {
		return nil, err
	}
	all, posted, month := p.asOne(plans, out.Limit.Amount)
	pace, open, err := p.spendWhole(out, plans, all, posted, month)
	if err != nil {
		return nil, err
	}
	out.Bills.Missing = p.missing(bills)
	var free money.Money
	if out.EndsWith, free, out.Lasts, err = wholeEndsAndFree(out.Limit.Amount, out.Left.Amount, out.Bills.Amount, open.PaidByTransfer, pace.Projected); err != nil {
		return nil, err
	}
	out.TooEarly = periodage.Of(p.from, p.to, p.now).Early()
	line := Line{
		From: p.from, To: lastDay(p.to),
		Limit: out.Limit.Amount, Spent: out.Spent.Amount, Left: out.Left.Amount,
		BillsDue: out.Bills, PaidByTransfer: out.PaidByTransfer, Free: free, State: OnTrack,
	}
	if !out.Lasts && !out.TooEarly && out.EndsWith.IsNegative() {
		line.ProjectedOver = out.EndsWith.Abs()
	}
	gone, err := out.Spent.Amount.Add(out.PaidByTransfer)
	if err != nil {
		return nil, err
	}
	if out.Limit.Amount.IsPositive() && budgeting.PercentSpent(gone, out.Limit.Amount) >= nearPercent {
		line.State = Near
	}
	if len(out.Left.Missing) > 0 || len(out.Limit.Missing) > 0 {
		line.State = Unavailable
	}
	p.stand(&line)
	out.Day, out.Days, out.DaysLeft, out.Elapsed = line.Day, line.Days, line.DaysLeft, line.Elapsed
	out.Standing, out.By = line.Standing, line.By
	out.PerDay = wholePerDay(free, out.DaysLeft)
	if !out.Lasts {
		out.RunsOut, err = p.runsOutAfter(*out, pace, open.Items, open.PaidByTransfer)
	}
	return out, err
}

// wholeCushionBase returns limit without carried-in and pool-covered money prorated over [p.from, p.to)
// identically to wholeLimit.
func (p picture) wholeCushionBase(plans []budgeting.Status, limit money.Money) (money.Money, error) {
	var totalCushion int64
	if err := p.forEachWindowPeriod(plans, func(v budgeting.ViewBudget, first bool) error {
		c, err := p.periodCushion(v, first)
		if err != nil {
			return err
		}
		if c.IsZero() {
			return nil
		}
		if c.Currency != p.base {
			totalCushion = -1
			return nil
		}
		if totalCushion < 0 {
			return nil
		}
		totalCushion, err = money.Add(totalCushion, c.Amount)
		return err
	}); err != nil {
		return money.Money{}, err
	}
	if totalCushion <= 0 || limit.Amount <= totalCushion {
		return money.Money{}, nil
	}
	return money.New(limit.Amount-totalCushion, p.base), nil
}

func (p picture) periodCushion(v budgeting.ViewBudget, first bool) (money.Money, error) {
	cur := v.Status.Limit.Currency
	inView := func(by money.Money) (money.Money, error) {
		return budgeting.RaiseInWindow(v.Budget, by, v.Start, v.End, p.from, p.to, p.rates)
	}
	total := money.Zero(p.base)
	if first && v.HasCarry && v.Carry.IsPositive() && v.Carry.Currency == cur {
		carried, err := inView(v.Carry)
		if err != nil {
			return money.Money{}, err
		}
		if total, err = total.Add(carried); err != nil {
			return money.Money{}, err
		}
	}
	if pool := v.Budget.PoolCoverIn(v.Start); pool > 0 {
		pooled, err := inView(money.New(pool, cur))
		if err != nil {
			return money.Money{}, err
		}
		if total, err = total.Add(pooled); err != nil {
			return money.Money{}, err
		}
	}
	return total, nil
}

// wholeEndsAndFree computes EndsWith, free money after bills and transfer-paid bills, and Lasts.
func wholeEndsAndFree(limit, left, bills, paidByTransfer, projected money.Money) (endsWith, free money.Money, lasts bool, err error) {
	if endsWith, err = limit.Sub(projected); err != nil {
		return money.Money{}, money.Money{}, false, err
	}
	lasts = !endsWith.IsNegative()
	free, err = left.Sub(bills)
	if err == nil && paidByTransfer.IsPositive() {
		free, err = free.Sub(paidByTransfer)
	}
	return endsWith, free, lasts, err
}

// wholePerDay divides non-negative free money across the remaining days (today included) using floor
// division so the daily guidance never exceeds what is actually left.
func wholePerDay(free money.Money, daysLeft int) money.Money {
	return money.New(max(free.Amount, 0)/int64(daysLeft+1), free.Currency)
}

// missingBills names the currencies of a budget's bills that have no exchange rate.
func (p picture) missingBills(v budgeting.ViewBudget) []string {
	var line Line
	p.addUnratedBills(&line, v)
	return line.BillsDue.Missing
}

// wholeLimit is what the budgets allow in the days in view: their plan, what was raised, and what was
// carried into the first period of each. What a later period carries in is part of an earlier limit.
func (p picture) wholeLimit(r kernel.Reader, plans []budgeting.Status) (kernel.Total, error) {
	planned, _, planIssues := budgetview.WindowPlan(plans, p.from, p.to, p.rates)
	if err := nonRateIssueErr(planIssues); err != nil {
		return kernel.Total{}, err
	}
	amounts := []money.Money{money.New(planned, p.base)}
	if err := p.forEachWindowPeriod(plans, func(v budgeting.ViewBudget, first bool) error {
		more, err := p.periodExtra(v, first)
		if err != nil {
			return err
		}
		amounts = append(amounts, more)
		return nil
	}); err != nil {
		return kernel.Total{}, err
	}
	return p.sum(r, amounts)
}

func (p picture) forEachWindowPeriod(plans []budgeting.Status, fn func(v budgeting.ViewBudget, first bool) error) error {
	in := p.figures
	in.ShowPrior, in.Period.Anchor = false, p.from
	byID := make(map[string]budgeting.ViewBudget, len(p.views))
	for _, v := range p.views {
		byID[v.Budget.ID] = v
	}
	for _, plan := range plans {
		v, ok := byID[plan.Budget.ID]
		if !ok || v.Start.After(p.from) || !v.End.After(p.from) {
			v = budgeting.EvaluateViewBudget(plan.Budget, in)
		}
		for first := true; v.Start.Before(p.to); first = false {
			if !v.Valid {
				if !v.End.Before(p.to) {
					break
				}
				v = p.after(v)
				continue // Its limit has a rate, or the budget would have no figures at all.
			}
			if err := fn(v, first); err != nil {
				return err
			}
			if !v.End.Before(p.to) {
				break
			}
			v = p.after(v)
		}
	}
	return nil
}

// periodExtra returns what the days in view have of what was added to a period, and of what was carried into it when it
// is the first one. Both count as the limit does.
func (p picture) periodExtra(v budgeting.ViewBudget, first bool) (money.Money, error) {
	inView := func(by money.Money) (money.Money, error) {
		return budgeting.RaiseInWindow(v.Budget, by, v.Start, v.End, p.from, p.to, p.rates)
	}
	added, err := inView(money.New(v.Boost, v.Status.Limit.Currency))
	if err != nil || !first || !v.HasCarry {
		return added, err
	}
	carried, err := inView(v.Carry)
	if err != nil {
		return money.Money{}, err
	}
	return added.Add(carried)
}

// asOne returns a budget that tracks everything the budgets track, the transactions up to today
// that one of them counts, and all rated transactions up to today (including outgoing transfers
// so transfer-paid bills clear CommittedWithRates).
func (p picture) asOne(plans []budgeting.Status, limit money.Money) (domain.Budget, []domain.Transaction, []domain.Transaction) {
	all := domain.Budget{Limit: limit, Scope: domain.ScopeShared, OwnerID: Shared, Period: domain.PeriodMonthly}
	list := make([]domain.Budget, len(plans))
	covers := map[string]bool{}
	for i, plan := range plans {
		list[i] = plan.Budget
	}
	for _, v := range p.views {
		if v.Budget.IsSaving() || v.Budget.TrackingOnly || !v.Valid {
			continue
		}
		for id := range v.Covers {
			if !covers[id] {
				covers[id], all.CategoryIDs = true, append(all.CategoryIDs, id)
			}
		}
	}
	union := budgeting.PrepareSpendUnion(p.figures.Categories, list)
	until := budgeting.CountedUntil(p.from, p.to, p.now)
	var posted, month []domain.Transaction
	for i := range p.ratedMonth {
		t := &p.ratedMonth[i]
		if !dateutil.InRange(t.Date, p.from, until) {
			continue
		}
		month = append(month, *t)
		if _, counted, _ := union.Contribution(budgeting.WholeIn(*t, p.rates, p.base)); counted {
			posted = append(posted, *t)
		}
	}
	if len(p.unratedTxns) > 0 {
		month = budgeting.WithWorth(booked(*p.figures.Ledger, p.from, until), p.base, p.rates)
	}
	return all, posted, month
}

// spendingScopes returns the spending budgets that have figures, each tracking all categories it covers.
func (p picture) spendingScopes() []domain.Budget {
	var out []domain.Budget
	for _, v := range p.views {
		if v.Budget.IsSaving() || v.Budget.TrackingOnly || !v.Valid {
			continue
		}
		b := v.Budget
		b.CategoryIDs = budgeting.ScopeOf(b, v.Covers).CategoryIDs
		out = append(out, b)
	}
	return out
}

// spendWhole fills in what was spent and what is left, and returns the pace and the bills that are
// still open. month holds all rated transactions through today (including outgoing transfers) so
// transfer-paid recurring bills settle CommittedWithAccounts without entering spend or pace totals.
func (p picture) spendWhole(out *Whole, plans []budgeting.Status, all domain.Budget, posted, month []domain.Transaction) (budgeting.Pace, budgeting.CommittedResult, error) {
	none := budgeting.Pace{}
	// What a transfer paid is told apart from what was spent, and both are gone.
	open, err := budgeting.CommittedTogether(p.spendingScopes(), p.figures.Recurring, month, p.figures.Known(), out.Limit.Amount, p.from, p.to, p.rates, p.figures.StillDue)
	if err != nil {
		return none, budgeting.CommittedResult{}, err
	}
	gone, err := p.goneTogether(p.partsInView())
	if err != nil {
		return none, budgeting.CommittedResult{}, err
	}
	if out.Spent.Amount, err = gone.Sub(open.PaidByTransfer); err != nil {
		return none, budgeting.CommittedResult{}, err
	}
	out.Left.Missing = p.missing(append(out.Limit.Missing, out.Spent.Missing...))
	if out.Left.Amount, err = out.Limit.Amount.Sub(out.Spent.Amount); err != nil {
		return none, budgeting.CommittedResult{}, err
	}
	out.Bills.Amount = open.Required
	out.PaidByTransfer = open.PaidByTransfer
	paid, err := budgeting.PostedRecurring(all, p.figures.Recurring, posted, p.from, p.to, p.base, p.rates)
	if err != nil {
		return none, budgeting.CommittedResult{}, err
	}
	once, days, err := p.spentOnce(plans, posted)
	if err != nil {
		return none, budgeting.CommittedResult{}, err
	}
	if paid, err = paid.Add(once); err != nil {
		return none, budgeting.CommittedResult{}, err
	}
	scheduled := open.Required
	if open.PaidByTransfer.IsPositive() {
		if scheduled, err = scheduled.Add(open.PaidByTransfer); err != nil {
			return none, budgeting.CommittedResult{}, err
		}
	}
	pace := budgeting.ProjectBudgetPace(budgeting.Status{Budget: all, Spent: out.Spent.Amount, Remaining: out.Left.Amount}, paid, scheduled, days, p.from, p.to, p.now)
	return pace, open, pace.Error
}

// spentOnce adds up what the budgets without a pace of their own spent besides their bills: all of it on one
// day of the days in view. All budgets together expect no more of that, as each of these budgets does. days is
// on how many days the one that has the most of them spent something.
func (p picture) spentOnce(plans []budgeting.Status, posted []domain.Transaction) (once money.Money, days int, err error) {
	once = money.Zero(p.base)
	list, scopes, own := make([]domain.Budget, len(plans)), map[string]domain.Budget{}, map[string]int{}
	for i, plan := range plans {
		list[i] = plan.Budget
	}
	for _, b := range p.spendingScopes() {
		if own[b.ID], err = budgeting.SpendingDays(b, p.figures.Recurring, posted, p.from, p.to, p.rates); err != nil {
			return once, 0, err
		}
		scopes[b.ID], days = b, max(days, own[b.ID])
	}
	union := budgeting.PrepareSpendUnion(p.figures.Categories, list)
	for _, t := range posted {
		parts, _, _ := union.AttributedContribution(budgeting.WholeIn(t, p.rates, p.base))
		for id, part := range parts {
			if own[id] > 1 {
				continue
			}
			if bill, err := budgeting.PaysBill(scopes[id], p.figures.Recurring, t, p.rates); err != nil || bill {
				if err != nil {
					return once, 0, err
				}
				continue
			}
			if part, err = p.rates.Convert(part, p.base); err == nil {
				once, err = once.Add(part)
			}
			if err != nil {
				return once, 0, err
			}
		}
	}
	return once, days, nil
}

// runsOut is the first day that ends above the limit when bills are paid on their day and everything
// else goes on as it did.
func (p picture) runsOut(whole Whole, pace budgeting.Pace, open []budgeting.CommittedItem) (time.Time, error) {
	return p.runsOutAfter(whole, pace, open, money.Zero(p.base))
}

func (p picture) runsOutAfter(whole Whole, pace budgeting.Pace, open []budgeting.CommittedItem, paidByTransfer money.Money) (time.Time, error) {
	today := dateutil.DayStart(p.now)
	// What is still to come besides bills, spread evenly over the time that is left.
	rest, err := pace.Projected.Sub(whole.Spent.Amount)
	if err == nil {
		rest, err = rest.Sub(whole.Bills.Amount)
	}
	if err == nil && paidByTransfer.IsPositive() {
		rest, err = rest.Sub(paidByTransfer)
	}
	if err != nil {
		return time.Time{}, err
	}
	bills := money.Zero(p.base)
	if paidByTransfer.IsPositive() {
		bills = paidByTransfer
	}
	for day := today; day.Before(p.to); day = day.AddDate(0, 0, 1) {
		next := day.AddDate(0, 0, 1)
		since := day
		if day.Equal(today) {
			since = p.from // what is late is paid today
		}
		for _, bill := range open {
			if bill.Smoothed {
				continue
			}
			for _, payment := range bill.Payments {
				if !dateutil.InRange(payment.Day, since, next) {
					continue
				}
				if bills, err = bills.Add(payment.Amount); err != nil {
					return time.Time{}, err
				}
			}
		}
		other, err := rest.MulDiv(int64(next.Sub(p.now)), int64(p.to.Sub(p.now)), money.RoundHalfAwayFromZero)
		if err == nil {
			other, err = other.Add(bills)
		}
		if err != nil {
			return time.Time{}, err
		}
		if other.Amount > whole.Left.Amount.Amount {
			return day, nil
		}
	}
	return time.Time{}, nil
}
