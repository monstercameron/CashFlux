// SPDX-License-Identifier: MIT

package dashboard

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountview"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dashboardview"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/liquidity"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/tasksort"
)

// firstOf returns at most the first limit rows; a limit of zero returns them all.
func firstOf[T any](rows []T, limit int) []T {
	if limit > 0 && len(rows) > limit {
		return rows[:limit]
	}
	return rows
}

// accountList returns the balances of the accounts in view.
func (f *facts) accountList(cleared bool, limit int) (*Accounts, error) {
	balance := ledger.BalanceThrough
	if cleared {
		balance = ledger.ClearedBalanceThrough
	}
	out := &Accounts{Total: len(f.accounts)}
	for _, account := range firstOf(f.accounts, limit) {
		amount, err := balance(account, f.all, f.today)
		if err != nil {
			return nil, err
		}
		// A debt is stored negative or as the amount owed; it reads as money owed either way.
		if account.Class == domain.ClassLiability && amount.IsPositive() {
			if amount, err = amount.NegChecked(); err != nil {
				return nil, err
			}
		}
		out.Rows = append(out.Rows, AccountRow{ID: account.ID, Name: account.Name, Balance: amount})
	}
	return out, nil
}

// recent returns the latest transactions up to today, newest first.
func (f *facts) recent(limit int) []domain.Transaction {
	past := make([]domain.Transaction, 0, len(f.transactions))
	for _, txn := range f.transactions {
		if txn.Date.Before(f.tomorrow()) {
			past = append(past, txn)
		}
	}
	if limit <= 0 {
		limit = len(past)
	}
	return ledger.Recent(past, limit)
}

// unpaidBills returns the coming bills that nobody has paid, soonest first.
func (f *facts) unpaidBills() ([]bills.Bill, error) {
	paid, err := paidBills(f.r)
	if err != nil {
		return nil, err
	}
	coming := bills.UpcomingAll(f.household, f.recurring, f.today)
	return bills.FilterPaid(coming, func(bill bills.Bill) bool {
		return slices.ContainsFunc(bill.Identities(), func(id string) bool { return paid[occurrence(id, bill.DueDate)] })
	}, f.all), nil
}

func (f *facts) billList(limit int) (*Bills, error) {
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

// budgetStatuses measures every budget over the period of its own that holds the given days, as
// the Budgets page does.
func (f *facts) budgetStatuses(start, end time.Time) (statuses []budgeting.Status, unavailable []string) {
	input := budgeting.ViewInput{
		Ledger:       &f.everything,
		Period:       budgeting.ResolveViewPeriod(start, end, f.now, f.prefs.WeekStartWeekday(), f.prefs.PayAnchor()),
		Transactions: f.everything, Categories: f.categories, Recurring: f.recurring,
		Rates: f.rates, Base: f.rates.Base, PoolRollover: f.prefs.BudgetRolloverLeftover,
	}
	for _, budget := range f.budgets {
		view := budgeting.EvaluateViewBudget(budget, input)
		if view.Status.Budget.Name == "" {
			view.Status.Budget.Name = f.categoryName(budget.CategoryID)
		}
		if view.Error != nil {
			unavailable = append(unavailable, view.Status.Budget.Name)
			continue
		}
		statuses = append(statuses, view.Status)
	}
	return statuses, unavailable
}

func (f *facts) budgetList(atRisk bool, limit int) *Budgets {
	statuses, unavailable := f.budgetStatuses(f.view.Start, f.view.End)
	out := &Budgets{Total: len(f.budgets), Unavailable: unavailable}
	for _, status := range statuses {
		if atRisk && status.State != budgeting.StateNear && status.State != budgeting.StateOver {
			continue
		}
		out.Rows = append(out.Rows, BudgetRow{ID: status.Budget.ID, Name: status.Budget.Name, Percent: status.Percent, State: status.State})
	}
	out.Rows = firstOf(out.Rows, limit)
	return out
}

func (f *facts) goalFacts(nearest bool) *Goals {
	out := &Goals{GoalFacts: dashboardview.DeriveGoals(f.goals, f.tasks, f.rates, f.today)}
	if featured, ok := out.GoalFacts.Featured(nearest); ok {
		out.Featured = &featured
	}
	return out
}

// taskList puts overdue to-dos first and the others in the chosen order.
func (f *facts) taskList(order tasksort.Mode, limit int, showDone bool) *Tasks {
	var late, open, done []TaskRow
	for _, task := range tasksort.OrderBy(f.tasks, order) {
		row := TaskRow{Task: task}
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
	out := &Tasks{Open: len(open), Done: len(done), Rows: slices.Clone(firstOf(open, limit))}
	out.More = out.Open - len(out.Rows)
	if showDone {
		out.Rows = append(out.Rows, firstOf(done, limit)...)
	}
	return out
}

// forecast adds up the cash that is free to use, now and after planned payments. Transactions that
// are already entered for a later day count from that day.
func (f *facts) forecast() (*Forecast, error) {
	planned := accountview.PrepareProjectionInputs(f.recurring)
	var free []domain.Account
	for _, account := range f.accounts {
		if account.Class != domain.ClassLiability && liquidity.Of(account, f.today) == liquidity.Available {
			free = append(free, account)
		}
	}
	after := func(days int) (kernel.Total, error) {
		sum, err := kernel.NewSummer(f.r)
		if err != nil {
			return kernel.Total{}, err
		}
		for _, account := range free {
			balance, err := ledger.BalanceThrough(account, f.all, f.today.AddDate(0, 0, days))
			if err != nil {
				return kernel.Total{}, err
			}
			projection, err := planned.ProjectFor(account, balance, f.today, days)
			if err != nil {
				return kernel.Total{}, err
			}
			if err := sum.Add(money.New(projection.End, balance.Currency)); err != nil {
				return kernel.Total{}, err
			}
		}
		return sum.Total(), nil
	}
	out := &Forecast{Accounts: len(free)}
	for _, step := range []struct {
		days  int
		total *kernel.Total
	}{{0, &out.Today}, {30, &out.In30}, {60, &out.In60}, {90, &out.In90}} {
		total, err := after(step.days)
		if err != nil {
			return nil, err
		}
		*step.total = total
	}
	return out, nil
}
