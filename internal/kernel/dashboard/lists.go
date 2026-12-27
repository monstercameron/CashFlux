// SPDX-License-Identifier: MIT

package dashboard

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountview"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/dashboardview"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/ledger"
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
	balances, err := f.balances(cleared)
	if err != nil {
		return nil, err
	}
	out := &Accounts{Total: len(f.accounts)}
	for _, account := range firstOf(f.accounts, limit) {
		amount := balances[account.ID]
		// A debt is stored negative or as the amount owed. An overpaid one is money owned.
		if account.InflowSign() < 0 {
			if amount, err = amount.NegChecked(); err != nil {
				return nil, err
			}
		}
		out.Rows = append(out.Rows, AccountRow{ID: account.ID, Name: account.Name, Balance: amount})
	}
	return out, nil
}

// budgetStatuses measures every budget over the period of its own that holds the given days, as
// the Budgets page does. One that begins after their month is left out.
func (f *facts) budgetStatuses(start, end time.Time) (statuses []budgeting.Status, unavailable []string) {
	isToday := start.Equal(f.today) && end.Equal(f.end)
	if isToday && f.todayBudgetsDone {
		return slices.Clone(f.todayBudgets), slices.Clone(f.todayUnavailable)
	}
	input := budgeting.ViewInput{
		Ledger:       &f.everything,
		Period:       budgeting.ResolveViewPeriod(start, end, f.now, f.prefs.WeekStartWeekday(), f.prefs.PayAnchor()),
		Transactions: f.everything, Accounts: f.household, Categories: f.categories, Recurring: f.recurring,
		Rates: f.rates, Base: f.rates.Base, PoolRollover: f.prefs.BudgetRolloverLeftover, HouseholdMethod: f.method,
	}
	for _, budget := range f.budgets {
		own, begun := input, false
		if own.Period, begun = input.Period.For(budget, monthAfter(end)); !begun {
			continue
		}
		view := budgeting.EvaluateViewBudget(budget, own)
		if view.Status.Budget.Name == "" {
			view.Status.Budget.Name = f.categoryName(budget.CategoryID)
		}
		if view.Error != nil {
			unavailable = append(unavailable, view.Status.Budget.Name)
			continue
		}
		status := withTransferPaid(view)
		statuses = append(statuses, status)
	}
	if isToday {
		f.todayBudgets, f.todayUnavailable, f.todayBudgetsDone = slices.Clone(statuses), slices.Clone(unavailable), true
	}
	return statuses, unavailable
}

// withTransferPaid includes recurring bills of this budget that were already paid by outgoing
// transfer so Home agrees with the Budgets page on what is over or near its limit.
func withTransferPaid(view budgeting.ViewBudget) budgeting.Status {
	if view.CommitmentError != nil {
		return view.Status
	}
	return view.Status.WithPaid(view.Committed.PaidByTransfer)
}

// monthAfter returns the first day after the month of the last day before end.
func monthAfter(end time.Time) time.Time {
	return dateutil.AddMonths(dateutil.MonthStart(end.AddDate(0, 0, -1)), 1)
}

// budgetRow is a budget with its figures.
func budgetRow(status budgeting.Status) (BudgetRow, error) {
	row := BudgetRow{
		ID: status.Budget.ID, Name: status.Budget.Name, State: status.State, Percent: status.Percent,
		Spent: status.Spent, Limit: status.Limit, Lacking: money.Zero(status.Spent.Currency),
		Saving: status.Budget.IsSaving(), Short: money.Zero(status.Spent.Currency),
	}
	way, difference, err := compare(status.Limit, status.Spent)
	if err != nil {
		return BudgetRow{}, err
	}
	switch {
	case way == More && !row.Saving:
		row.Lacking = difference
	case way == Less && row.Saving:
		row.Short = difference
	}
	return row, nil
}

// budgetList returns the budgets today, worst first.
func (f *facts) budgetList(atRisk bool, limit int) (*Budgets, error) {
	statuses, unavailable := f.budgetStatuses(f.today, f.end)
	budgeting.SortViewStatuses(statuses, nil)
	// To save too little is not to spend too much, so what is overspent goes before it.
	slices.SortStableFunc(statuses, func(a, b budgeting.Status) int { return overspent(b) - overspent(a) })
	out := &Budgets{Total: len(statuses) + len(unavailable), Unavailable: unavailable, Missing: f.budgetsWithoutRate()}
	members, err := kernel.List(f.r, kernel.Members)
	if err != nil {
		return nil, err
	}
	for _, status := range statuses {
		saving := status.Budget.IsSaving()
		switch {
		case overspent(status) == 1:
			out.Over++
		case saving && status.State == budgeting.StateOver:
			out.Behind++
		case !saving && status.State == budgeting.StateNear:
			out.Near++
		default: // a budget for saving that has nearly got its money is on track
			out.Fine++
			if atRisk {
				continue
			}
		}
		if len(out.Rows) == limit {
			continue
		}
		row, err := budgetRow(status)
		if err != nil {
			return nil, err
		}
		pace := budgeting.ProjectPaceMarker(status, money.Zero(status.Spent.Currency), status.Start, status.End, f.end)
		if pace.Error != nil {
			return nil, pace.Error
		}
		row.Pace, row.Owner = pace.MarkerPct, domain.OwnerName(members, status.Budget.OwnerID)
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}

// overspent is 1 for a budget whose limit is spent and more, and 0 for others.
func overspent(status budgeting.Status) int {
	if status.State == budgeting.StateOver && !status.Budget.IsSaving() {
		return 1
	}
	return 0
}

// budgetsWithoutRate lists the currencies without an exchange rate that keep begun budgets from
// being worked out, checking both budget limits and counted transactions.
func (f *facts) budgetsWithoutRate() []string {
	missing := map[string]bool{}
	// Nearly always every currency has a rate, and then no budget has to go through the transactions.
	var unrated []*domain.Transaction
	rated := map[string]bool{"": true}
	for i := range f.everything {
		code := f.everything[i].Amount.Currency
		has, asked := rated[code]
		if !asked {
			has = f.rates.Has(code)
			rated[code] = has
		}
		if !has {
			unrated = append(unrated, &f.everything[i])
		}
	}
	period := budgeting.ResolveViewPeriod(f.today, f.end, f.now, f.prefs.WeekStartWeekday(), f.prefs.PayAnchor())
	after := monthAfter(f.end)
	for _, budget := range f.budgets {
		own, begun := period.For(budget, after)
		if !begun {
			continue
		}
		if code := budget.Limit.Currency; code != "" && !f.rates.Has(code) {
			missing[code] = true
		}
		if len(unrated) == 0 {
			continue
		}
		covers := categorytree.DescendantsOfAll(f.categories, budget.TrackedCategoryIDs())
		start, end := budgeting.PeriodRangeAnchored(budget.Period, own.Anchor, own.WeekStart, own.PayCycleAnchor)
		for _, txn := range unrated {
			if txn.Date.Before(start) || !txn.Date.Before(end) {
				continue
			}
			if !budget.TracksCategory(txn.CategoryID) && !covers[txn.CategoryID] {
				continue
			}
			missing[txn.Amount.Currency] = true
		}
	}
	return slices.Sorted(maps.Keys(missing))
}

// recent returns the latest transactions up to today, newest first.
func (f *facts) recent(limit int) []RecentRow {
	accounts := map[string]string{}
	for _, account := range f.household {
		accounts[account.ID] = account.Name
	}
	rows := []RecentRow{}
	for _, txn := range f.latest(limit) {
		category := txn.CategoryID
		var largest int64
		for _, split := range txn.Splits {
			if size := split.Amount.Abs().Amount; size > largest {
				category, largest = split.CategoryID, size
			}
		}
		row := RecentRow{
			ID: txn.ID, Name: txn.Payee, Category: f.categoryName(category), Account: accounts[txn.AccountID],
			Day: txn.Date, Amount: txn.Amount, Transfer: txn.IsTransfer(),
		}
		if row.Name == "" {
			row.Name = txn.Desc
		}
		rows = append(rows, row)
	}
	return rows
}

// latest returns the latest transactions up to today, newest first; a limit of zero returns all.
func (f *facts) latest(limit int) []domain.Transaction {
	tomorrow := f.tomorrow()
	if limit > 0 {
		return latestTop(f.transactions, tomorrow, limit)
	}
	past := make([]domain.Transaction, 0, len(f.transactions))
	for i := range f.transactions {
		if f.transactions[i].Date.Before(tomorrow) {
			past = append(past, f.transactions[i])
		}
	}
	return ledger.Recent(past, len(past))
}

// latestTop selects up to limit newest transactions dated strictly before before
// in one pass without copying or sorting the whole slice. Order matches ledger.Recent:
// newest Date first, breaking ties by smaller ID.
func latestTop(txns []domain.Transaction, before time.Time, limit int) []domain.Transaction {
	newer := func(a, b domain.Transaction) bool {
		if !a.Date.Equal(b.Date) {
			return a.Date.After(b.Date)
		}
		return a.ID < b.ID
	}
	out := make([]domain.Transaction, 0, min(limit, len(txns)))
	for i := range txns {
		if !txns[i].Date.Before(before) {
			continue
		}
		if len(out) == limit && !newer(txns[i], out[limit-1]) {
			continue
		}
		at := len(out)
		for at > 0 && newer(txns[i], out[at-1]) {
			at--
		}
		if len(out) < limit {
			out = append(out, txns[i])
		}
		copy(out[at+1:], out[at:])
		out[at] = txns[i]
	}
	return out
}

// openTasks returns the open to-dos by day, late ones first, those without a day last.
func (f *facts) openTasks() []TaskRow {
	var rows []TaskRow
	for _, task := range tasksort.OrderBy(f.tasks, tasksort.ModeDue) {
		if task.Status == domain.StatusDone {
			continue
		}
		rows = append(rows, TaskRow{
			ID: task.ID, Title: task.Title, Due: task.Due, Important: task.Priority == domain.PriorityHigh,
			Late: !task.Due.IsZero() && dateutil.DaysBetween(task.Due, f.today) > 0,
		})
	}
	return rows
}

func (f *facts) taskList(limit int) *Tasks {
	open := f.openTasks()
	out := &Tasks{Rows: firstOf(open, limit), Open: len(open)}
	for _, row := range open {
		if row.Late {
			out.Late++
		}
	}
	return out
}

// goalList returns the goals in use, soonest first, then those without a day, then reached ones.
func (f *facts) goalList(limit int) *Goals {
	out := &Goals{}
	missingCodes := map[string]bool{}
	for _, goal := range dashboardview.DeriveGoals(f.goals, f.tasks, f.rates, f.today).Rows {
		e := goal.Evaluation
		saved, pct := e.Coverage.Saved, e.Progress.Percent
		if goal.Goal.IsFinancial() {
			saved, pct = e.Coverage.Covered, e.Coverage.CoveragePercent
		}
		row := GoalRow{
			ID: goal.Goal.ID, Name: goal.Goal.Name, Financial: goal.Goal.IsFinancial(),
			Saved: saved, Target: goal.Goal.TargetAmount, Percent: pct,
			Month: goal.Goal.TargetDate, Reached: e.State == goals.StateCompleted, Unknown: e.Err != nil,
		}
		if row.Unknown {
			out.Unknown = append(out.Unknown, row.Name)
			if code := goal.Goal.TargetAmount.Currency; code != "" && !f.rates.Has(code) {
				missingCodes[code] = true
			}
			for _, alloc := range goal.Goal.Allocations {
				if code := alloc.Amount.Currency; code != "" && !f.rates.Has(code) {
					missingCodes[code] = true
				}
			}
		} else {
			out.Counted++
			row.OnTrack = e.State != goals.StateMissed && e.Pace != goals.PaceDueSoon
			if row.OnTrack {
				out.OnTrack++
			}
		}
		out.Rows = append(out.Rows, row)
	}
	out.UnknownCurrencies = slices.Sorted(maps.Keys(missingCodes))
	slices.SortStableFunc(out.Rows, func(a, b GoalRow) int {
		return cmp.Or(yesLast(a.Reached, b.Reached), yesLast(a.Month.IsZero(), b.Month.IsZero()), a.Month.Compare(b.Month))
	})
	out.Total, out.Rows = len(out.Rows), firstOf(out.Rows, limit)
	return out
}

// yesLast orders false before true.
func yesLast(a, b bool) int {
	switch {
	case a == b:
		return 0
	case b:
		return -1
	}
	return 1
}

// forecast adds up the counting cash accounts in view (including overdrawn ones), now and after
// planned payments. Transactions that are already entered for a later day count from that day.
func (f *facts) forecast() (*Forecast, error) {
	planned := accountview.PrepareProjectionInputs(f.recurring)
	accounts := f.cashAccounts()
	base, baseErr := f.balances(false)
	want := make(map[string]int, len(accounts))
	for i, a := range accounts {
		want[a.ID] = i
	}
	// Only transactions dated strictly after today can change balances at +30/+60/+90 days;
	// day-0 balances are already in base from f.balances(false).
	var futureByAcct [][]domain.Transaction
	if baseErr == nil {
		for i := range f.all {
			t := &f.all[i]
			idx, ok := want[t.AccountID]
			if !ok || !dateutil.CalendarDayUTC(t.Date).After(f.today) {
				continue
			}
			if futureByAcct == nil {
				futureByAcct = make([][]domain.Transaction, len(accounts))
			}
			futureByAcct[idx] = append(futureByAcct[idx], *t)
		}
	}
	after := func(days int) (kernel.Total, error) {
		sum, err := kernel.NewSummer(f.r)
		if err != nil {
			return kernel.Total{}, err
		}
		cutoff := f.today.AddDate(0, 0, days)
		for i, account := range accounts {
			var balance money.Money
			if baseErr != nil {
				balance, err = ledger.BalanceThrough(account, f.all, cutoff)
				if err != nil {
					return kernel.Total{}, err
				}
			} else {
				balance = base[account.ID]
				if days > 0 && futureByAcct != nil {
					for _, t := range futureByAcct[i] {
						if dateutil.CalendarDayUTC(t.Date).After(cutoff) {
							continue
						}
						balance, err = balance.Add(t.Amount)
						if err != nil {
							return kernel.Total{}, err
						}
					}
				}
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
	out := &Forecast{Accounts: len(accounts)}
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
