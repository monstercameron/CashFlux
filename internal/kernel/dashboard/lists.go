// SPDX-License-Identifier: MIT

package dashboard

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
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
		Rates: f.rates, Base: f.rates.Base, PoolRollover: f.prefs.BudgetRolloverLeftover, HouseholdMethod: f.method, Everyday: f.everyday,
	}
	if everyday, ok := input.EverydayBudget(); ok {
		if isToday {
			f.everydayNoRate = everyday.NoRate
		}
		if everyday.Valid {
			statuses = append(statuses, everyday.Status)
		} else {
			unavailable = append(unavailable, budgeting.EverydayID)
		}
	}
	for _, budget := range budgeting.OneByOne(f.budgets, f.method) {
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
		status := view.Status.Stands()
		statuses = append(statuses, status)
	}
	if isToday {
		f.todayBudgets, f.todayUnavailable, f.todayBudgetsDone = slices.Clone(statuses), slices.Clone(unavailable), true
	}
	return statuses, unavailable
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
	out := &Budgets{Total: len(statuses) + len(unavailable), Unavailable: unavailable, Missing: f.budgetsWithoutRate(), Everyday: f.method == budgeting.MethodFlex}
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
	if f.method == budgeting.MethodFlex {
		return f.everydayNoRate
	}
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
	accounts := make(map[string]domain.Account, len(f.household))
	for _, account := range f.household {
		accounts[account.ID] = account
	}
	rows := []RecentRow{}
	for _, txn := range f.latest(limit) {
		acct := accounts[txn.AccountID]
		category := txn.CategoryID
		var largest int64
		for _, split := range txn.Splits {
			if f.memberID != "" && !txn.LineBelongsTo(split, acct, f.memberID) {
				continue
			}
			if size := split.Amount.Abs().Amount; size > largest {
				category, largest = split.CategoryID, size
			}
		}
		row := RecentRow{
			ID: txn.ID, Name: txn.Payee, Category: f.categoryName(category), Account: acct.Name,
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
// Pace, standing, reached, percent and missing currencies come from saving.Book.GoalStatuses, the
// same function the Goals page uses.
func (f *facts) goalList(limit int) (*Goals, error) {
	book, err := f.savings()
	if err != nil {
		return nil, err
	}
	statuses, err := book.GoalStatuses(f.tasks)
	if err != nil {
		return nil, err
	}
	want := make(map[string]bool, len(f.goals))
	for _, g := range f.goals {
		if !g.Archived {
			want[g.ID] = true
		}
	}
	out := &Goals{}
	missingCodes := map[string]bool{}
	for _, st := range statuses {
		if !want[st.Goal.ID] {
			continue
		}
		row := GoalRow{
			ID: st.Goal.ID, Name: st.Goal.Name, Financial: st.Goal.IsFinancial(),
			Saved: st.Have, Target: st.Target, Percent: st.Percent,
			Month:   st.Goal.TargetDate,
			Reached: st.Standing == saving.StandingReached,
			Unknown: st.Standing == saving.StandingUnknown,
		}
		if row.Unknown {
			out.Unknown = append(out.Unknown, row.Name)
			for _, code := range st.Missing {
				missingCodes[code] = true
			}
		} else {
			out.Counted++
			row.OnTrack = st.Standing != saving.StandingLate && st.Standing != saving.StandingBehind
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
	return out, nil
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

// forecast returns the cash forecast now and in 30, 60 and 90 days from dues.Book.ForecastFor,
// the same function Planning uses, so Home and Planning agree on bills without an account,
// debt minimum payments, and missing exchange rates.
func (f *facts) forecast() (*Forecast, error) {
	accounts := f.cashAccounts()
	out := &Forecast{
		Accounts: len(accounts),
		Today:    kernel.Total{Amount: money.Zero(f.rates.Base)},
		In30:     kernel.Total{Amount: money.Zero(f.rates.Base)},
		In60:     kernel.Total{Amount: money.Zero(f.rates.Base)},
		In90:     kernel.Total{Amount: money.Zero(f.rates.Base)},
	}
	if len(accounts) == 0 {
		return out, nil
	}
	book, err := f.savings()
	if err != nil {
		return nil, err
	}
	var inView func(string) bool
	if f.limited {
		allowed := make(map[string]bool, len(f.accounts))
		for _, a := range f.accounts {
			allowed[a.ID] = true
		}
		inView = func(id string) bool { return allowed[id] }
	}
	fc, err := book.ForecastFor(f.today.AddDate(0, 0, 90), inView)
	if err != nil {
		return nil, err
	}
	today, err := fc.Start.Amount.Sub(fc.Overdrawn.Amount)
	if err != nil {
		return nil, err
	}
	out.Today = kernel.Total{Amount: today, Missing: union(fc.Start.Missing, fc.Overdrawn.Missing)}
	events := fc.Events
	var missing []string
	for _, step := range []struct {
		days  int
		total *kernel.Total
	}{{30, &out.In30}, {60, &out.In60}, {90, &out.In90}} {
		until := f.today.AddDate(0, 0, step.days)
		for ; len(events) > 0 && !events[0].Day.After(until); events = events[1:] {
			if events[0].Value == nil {
				missing = append(missing, events[0].Amount.Currency)
			}
		}
		*step.total = kernel.Total{
			Amount:  fc.Days[step.days].Amount,
			Missing: union(out.Today.Missing, missing),
		}
	}
	return out, nil
}
