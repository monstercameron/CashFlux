// SPDX-License-Identifier: MIT

package dashboard

import (
	"errors"
	"slices"

	"github.com/monstercameron/CashFlux/internal/attention"
	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dashboardview"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/insights"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/nwchange"
	"github.com/monstercameron/CashFlux/internal/recap"
	"github.com/monstercameron/CashFlux/internal/tasksort"
)

// unpaidBills returns the coming bills that nobody has paid, soonest first.
func (f *facts) unpaidBills() ([]bills.Bill, error) {
	payable, err := kernelread.Payable(f.r, f.now)
	if err != nil {
		return nil, err
	}
	coming := bills.UpcomingAll(f.household, f.recurring, f.today, f.rates)
	unpaid := bills.FilterPaid(coming, func(bill bills.Bill) bool {
		return slices.ContainsFunc(bill.Identities(), func(id string) bool {
			done, readErr := payable.Settled(id, bill.Named())
			err = errors.Join(err, readErr)
			return done
		})
	}, nil)
	if err != nil {
		return nil, err
	}
	return bills.Left(unpaid, payable.Rest)
}

func (f *facts) oldBills(limit int) (*Bills, error) {
	unpaid, err := f.unpaidBills()
	if err != nil {
		return nil, err
	}
	out := &Bills{Total: len(unpaid)}
	for _, bill := range firstOf(unpaid, limit) {
		row := Bill{Name: bill.Name, Due: bill.DueDate, Days: bill.DaysUntil, Amount: bill.Amount}
		if id, ok := bills.RecurringIDFromAccount(bill.AccountID); ok {
			row.RecurringID, row.AccountID = id, bill.AnchorAccountID
		} else {
			row.AccountID = bill.AccountID
		}
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}

func (f *facts) oldBudgets(atRisk bool, limit int) *Budgets {
	statuses, unavailable := f.budgetStatuses(f.start, f.end)
	out := &Budgets{Total: len(statuses) + len(unavailable), Unavailable: unavailable}
	for _, status := range statuses {
		if atRisk && status.State != budgeting.StateNear && status.State != budgeting.StateOver {
			continue
		}
		out.Rows = append(out.Rows, BudgetRow{ID: status.Budget.ID, Name: status.Budget.Name, Percent: status.Percent, State: status.State})
	}
	out.Rows = firstOf(out.Rows, limit)
	return out
}

func (f *facts) oldGoals(nearest bool) *OldGoals {
	out := &OldGoals{GoalFacts: dashboardview.DeriveGoals(f.goals, f.tasks, f.rates, f.today)}
	if featured, ok := out.GoalFacts.Featured(nearest); ok {
		out.Featured = &featured
	}
	return out
}

// oldTasks puts overdue to-dos first and the others in the chosen order.
func (f *facts) oldTasks(order tasksort.Mode, limit int, showDone bool) *OldTasks {
	var late, open, done []OldTaskRow
	for _, task := range tasksort.OrderBy(f.tasks, order) {
		row := OldTaskRow{Task: task}
		switch {
		case task.Status == domain.StatusDone:
			done = append(done, row)
		case !task.Due.IsZero() && task.Due.Before(f.today):
			row.Overdue = true
			late = append(late, row)
		default:
			open = append(open, row)
		}
	}
	open = append(late, open...)
	out := &OldTasks{Open: len(open), Done: len(done), Rows: slices.Clone(firstOf(open, limit))}
	out.More = out.Open - len(out.Rows)
	if showDone {
		out.Rows = append(out.Rows, firstOf(done, limit)...)
	}
	return out
}

// highlight returns the most unusual change in this month's spending, nil when nothing stands out.
func (f *facts) highlight() (*insights.Anomaly, error) {
	start := dateutil.MonthStart(f.today)
	spending, _ := f.between(f.ledger, dateutil.AddMonths(start, -3), dateutil.AddMonths(start, 1))
	names := make(map[string]string, len(f.categories))
	for _, category := range f.categories {
		names[category.ID] = category.Name
	}
	found, err := insights.Monthly(spending, names, f.today, f.rates)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

// attention ranks what needs somebody today.
func (f *facts) attention(cfg attention.Config) ([]attention.Item, error) {
	in := attention.Inputs{Now: f.today, Tasks: f.tasks}
	if cfg.Bills {
		unpaid, err := f.unpaidBills()
		if err != nil {
			return nil, err
		}
		in.Bills = unpaid
	}
	if cfg.Budgets {
		in.Budgets, _ = f.budgetStatuses(f.today, f.tomorrow())
	}
	if cfg.Stale {
		unconfirmed, err := f.unconfirmedAccounts()
		if err != nil {
			return nil, err
		}
		in.Stale = unconfirmed
	}
	if cfg.Spending {
		highlight, err := f.highlight()
		if err != nil {
			return nil, err
		}
		in.Anomaly = highlight
	}
	return attention.Rank(in, cfg), nil
}

func (f *facts) oldUnconfirmed() (*OldUnconfirmed, error) {
	accounts, err := f.unconfirmedAccounts()
	if err != nil {
		return nil, err
	}
	out := &OldUnconfirmed{Coverage: freshness.Measure(f.household, f.windows, f.now)}
	for _, account := range accounts {
		out.Rows = append(out.Rows, f.unconfirmedRow(account))
	}
	return out, nil
}

// oldRecap sums up the month of the view: up to today for the current month, all of an earlier one.
func (f *facts) oldRecap() (*OldRecap, error) {
	day := f.anchor()
	month := dateutil.MonthStart(day)
	next := dateutil.AddMonths(month, 1)
	typical, _ := f.between(f.ledger, dateutil.AddMonths(month, -recap.TypicalLookbackMonths), next)
	_, noRate := f.between(f.ledger, dateutil.AddMonths(month, -1), next)
	accounts := ledger.Convertible(f.accounts, f.rates)
	noBalance, err := balancesheet.MissingThrough(f.accounts, f.all, day, f.rates)
	if err != nil {
		return nil, err
	}
	facts, err := recap.Compute(day, typical, f.transactions, accounts, f.rates)
	if err != nil {
		return nil, err
	}
	return &OldRecap{
		MonthRecap: facts, Day: day,
		TopCategory: f.categoryName(facts.TopCategoryID), Mover: f.categoryName(facts.MoverID),
		Missing: union(noRate, noBalance.Net),
	}, nil
}

// oldWorth returns the position in view, with the household's beside it when the view is limited.
func (f *facts) oldWorth() (OldWorth, error) {
	out, err := f.position(f.accounts)
	if err != nil {
		return OldWorth{}, err
	}
	history, _, err := f.history(nwchange.MonthToDate(f.today).Since, historyMonths)
	if err != nil {
		return OldWorth{}, err
	}
	out.History = history
	// A household that began this month has moved since then, and one that began today not at all.
	since := history[max(0, len(history)-2)]
	month, start, end := since.Day, since.Amount, history[len(history)-1].Amount
	change, err := end.Sub(start)
	if err != nil {
		return OldWorth{}, err
	}
	out.Month = OldMovement{From: month, To: f.today, Start: start, End: end, Change: change}
	if !f.limited {
		return out, nil
	}
	household, err := f.position(f.household)
	if err != nil {
		return OldWorth{}, err
	}
	out.Household = &household
	return out, nil
}

// oldTrend returns net worth over the last months of the view, with the current figure at the end.
func (f *facts) oldTrend(months int) (*OldTrend, error) {
	last := dateutil.MonthStart(f.today)
	if !f.current() {
		last = dateutil.MonthStart(f.end)
	}
	points, missing, err := f.history(last, months)
	if err != nil {
		return nil, err
	}
	out := &OldTrend{Points: points, Low: points[0].Amount, High: points[0].Amount, Missing: missing}
	for _, point := range points {
		if point.Amount.Amount < out.Low.Amount {
			out.Low = point.Amount
		}
		if point.Amount.Amount > out.High.Amount {
			out.High = point.Amount
		}
	}
	out.Change, err = points[len(points)-1].Amount.Sub(points[0].Amount)
	return out, err
}
