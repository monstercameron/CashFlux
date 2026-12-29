// SPDX-License-Identifier: MIT

package dashboard

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/scope"
	"github.com/monstercameron/CashFlux/internal/setup"
)

// facts are the records behind one reading of the page. All figures come from the same facts, so
// two tiles can never disagree.
type facts struct {
	r kernel.Reader
	// start is the first day of the period the figures are about and end the day after its last.
	start, end time.Time
	// limited is true when not every account of the household is in view.
	limited bool
	// memberID is non-empty when the page is viewed for one member.
	memberID string

	now    time.Time
	today  time.Time
	rates  currency.Rates
	method budgeting.Methodology
	prefs  prefs.Prefs
	// windows say after how many days a balance needs confirming.
	windows freshness.Windows

	// household is every account and accounts those in view.
	household, accounts []domain.Account
	// all is every transaction and transactions those in view, both as they were entered.
	all, transactions []domain.Transaction
	links             []domain.TxnLink
	// everything is every transaction and ledger those in view, both after refunds.
	everything, ledger budgeting.NettedLedger
	// book says what was spent, earned and kept in the accounts in view. On Home it holds only the
	// months that Home looks at, so ask began for the first record.
	book *lookback.Book
	// asked is what book was asked for.
	asked lookback.Asked

	categories      []domain.Category
	budgets         []domain.Budget
	recurring       []domain.Recurring
	budgetRecurring []domain.Recurring
	goals           []domain.Goal
	tasks           []domain.Task

	setup Setup
	// saved is what savings read and spend what toSpend returned, once somebody asked.
	saved *saving.Book
	spend *saving.ToSpend
	// balances memoizes BalancesThrough / ClearedBalancesThrough without copying f.all per account. bals can
	// also hold accounts that are not looked at.
	balDone, clearedBalDone bool
	bals, clearedBals       map[string]money.Money
	// todayBudgets memoizes budgetStatuses(f.today, f.end) shared by budgetNeeds and budgetList.
	todayBudgetsDone bool
	todayBudgets     []budgeting.Status
	todayStandings   map[string]budgeting.Standing
	todayUnavailable []string
	// noRate is what budgetsWithoutRate found.
	noRateDone bool
	noRate     []string
	// everyday is what the flex method allows.
	everyday budgeting.FlexPlan
	// billsDue says what is still due and what every transfer to a debt paid.
	billsDue *kernelread.BillsDue
	// matched says which due date of a bill each payment belongs to.
	matched bills.Matches
	// followed keeps what evaluating a budget found out for the next one, see budgeting.Followed.
	followed budgeting.Followed
}

// began returns the day of the oldest transaction that book is about, also when that lies before the
// months it holds. It is false when there is none up to today.
func (f *facts) began() (time.Time, bool) {
	if f.asked.Line != nil || f.asked.From.IsZero() {
		return f.book.First()
	}
	var first, near time.Time
	for i := range f.all {
		t := &f.all[i]
		if f.asked.Account != nil && !f.asked.Account(t.AccountID) {
			continue
		}
		// No clock on earth is two days from another, so only a date before near can be on an earlier day.
		if !near.IsZero() && !t.Date.Before(near) {
			continue
		}
		if day := dateutil.CalendarDayUTC(t.Date); near.IsZero() || day.Before(first) {
			first, near = day, day.AddDate(0, 0, 2)
		}
	}
	return first, !near.IsZero() && !first.After(f.today)
}

func (f *facts) balances(cleared bool) (map[string]money.Money, error) {
	if cleared {
		if !f.clearedBalDone {
			m, err := ledger.ClearedBalancesThrough(f.accounts, f.all, f.today)
			if err != nil {
				return nil, err
			}
			f.clearedBals, f.clearedBalDone = m, true
		}
		return f.clearedBals, nil
	}
	if !f.balDone {
		m, err := ledger.BalancesThrough(f.accounts, f.all, f.today)
		if err != nil {
			return nil, err
		}
		f.bals, f.balDone = m, true
	}
	return f.bals, nil
}

// tomorrow is the first moment that is not part of today.
func (f *facts) tomorrow() time.Time { return f.today.AddDate(0, 0, 1) }

// current reports whether today is part of the period.
func (f *facts) current() bool {
	return !f.today.Before(f.start) && f.today.Before(f.end)
}

// anchor is the day trailing figures end on: today, or the last day of a period without today.
func (f *facts) anchor() time.Time {
	if f.current() {
		return f.today
	}
	return f.end.AddDate(0, 0, -1)
}

// read loads this month up to today for one member, or for everyone when memberID is empty.
func read(r kernel.Reader, now, today time.Time, memberID string) (*facts, error) {
	view := scope.ReportScope{}
	if memberID != "" {
		if _, err := kernel.Require(r, kernel.Members, memberID); err != nil {
			return nil, err
		}
		view.Owners = []string{memberID}
	}
	start := dateutil.MonthStart(today)
	f, err := readScopeFor(r, now, today, view, start, today.AddDate(0, 0, 1), memberID, dateutil.AddMonths(start, 1-cashFlowMonths))
	if err != nil || memberID == "" {
		return f, err
	}
	theirs := func(ownerID string) bool { return domain.InViewOf(ownerID, memberID) }
	f.budgets = slices.DeleteFunc(f.budgets, func(budget domain.Budget) bool { return !theirs(budget.OwnerID) })
	f.goals = slices.DeleteFunc(f.goals, func(goal domain.Goal) bool { return !theirs(goal.OwnerID) })
	f.tasks = slices.DeleteFunc(f.tasks, func(task domain.Task) bool { return !theirs(task.MemberID) })
	return f, nil
}

// readScope loads the figures of a period for some of the accounts.
func readScope(r kernel.Reader, now, today time.Time, view scope.ReportScope, start, end time.Time) (*facts, error) {
	return readScopeFor(r, now, today, view, start, end, "", time.Time{})
}

// readScopeFor loads the figures of a period. since is the first day that they look back to, or zero
// when that can be any day: what was spent and earned is not worked out for transactions before it.
func readScopeFor(r kernel.Reader, now, today time.Time, view scope.ReportScope, start, end time.Time, memberID string, since time.Time) (*facts, error) {
	f := &facts{r: r, now: now, today: today, start: start, end: end, limited: !view.IsAll(), memberID: memberID}
	settings, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	if f.prefs, err = kernelread.Preferences(r); err != nil {
		return nil, err
	}
	f.rates, f.method, f.windows = kernelread.Rates(settings), settings.BudgetMethod(), kernelread.FreshnessWindows(settings)
	if f.everyday, err = kernelread.FlexPlan(r, settings); err != nil {
		return nil, err
	}
	if err := f.records(); err != nil {
		return nil, err
	}
	if err := f.payDebts(); err != nil {
		return nil, err
	}
	if err := kernel.Turn(r); err != nil {
		return nil, err
	}
	if f.setup, err = f.setupSteps(); err != nil {
		return nil, err
	}
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return nil, err
	}
	f.links = links
	ids := scope.ResolveScope(f.household, view, func(a domain.Account) string { return a.Institution })
	f.accounts = scope.ApplyScopeToAccounts(f.household, ids)
	f.everything = budgeting.WithAccountOwners(budgeting.NewNettedLedgerAsOf(f.all, f.today, links), f.household)
	f.transactions, f.ledger = f.all, f.everything
	// Archived accounts stay out of f.accounts (active list, net worth, spendable cash),
	// while an unscoped household view keeps their historical transactions in f.book and f.ledger
	// so Home agrees with Reports and Budgets (#865). In a member's view, payments follow the
	// shared payment-ownership rule (Transaction.BelongsTo) across all accounts, matching
	// Transactions.Page(MemberIDs: [memberID]) and f.book.
	var householdByID map[string]domain.Account
	switch {
	case memberID != "":
		householdByID = make(map[string]domain.Account, len(f.household))
		for _, a := range f.household {
			householdByID[a.ID] = a
		}
		f.transactions = txnsBelongingTo(f.all, householdByID, memberID)
		f.ledger = budgeting.NettedLedger(txnsBelongingTo(f.everything, householdByID, memberID))
	case f.limited:
		f.transactions = scope.ApplyScopeToTxns(f.all, ids)
		f.ledger = budgeting.NettedLedger(scope.ApplyScopeToTxns(f.everything, ids))
	}
	if err := kernel.Turn(r); err != nil {
		return nil, err
	}
	f.asked = buildAsked(f, ids, householdByID, memberID)
	if f.asked.Line == nil && !since.IsZero() {
		// The day of a member's first transaction depends on who owns its lines, so theirs are all read.
		f.asked.From, f.asked.To = since, end.AddDate(0, 0, -1)
	}
	f.book, err = lookback.New(f.all, links, f.rates, f.today, f.asked)
	return f, err
}

func txnsBelongingTo(all []domain.Transaction, byID map[string]domain.Account, memberID string) []domain.Transaction {
	out := make([]domain.Transaction, 0, len(all))
	for i := range all {
		if all[i].BelongsTo(byID[all[i].AccountID], memberID) {
			out = append(out, all[i])
		}
	}
	return out
}

func buildAsked(f *facts, ids []string, householdByID map[string]domain.Account, memberID string) lookback.Asked {
	if memberID != "" {
		return lookback.Asked{
			Line: func(t domain.Transaction, line counted.Line) bool {
				return t.LineBelongsTo(line.Split, householdByID[t.AccountID], memberID)
			},
		}
	}
	if f.limited {
		idSet := make(map[string]bool, len(ids))
		for _, id := range ids {
			idSet[id] = true
		}
		return lookback.Asked{
			Account: func(id string) bool { return idSet[id] },
		}
	}
	return lookback.Asked{}
}

func (f *facts) records() (err error) {
	if f.household, err = kernelread.Accounts(f.r); err != nil {
		return err
	}
	if f.all, err = kernel.List(f.r, kernel.Transactions); err != nil {
		return err
	}
	if f.categories, err = kernel.List(f.r, kernel.Categories); err != nil {
		return err
	}
	if f.budgets, err = kernel.List(f.r, kernel.Budgets); err != nil {
		return err
	}
	if f.recurring, err = kernelread.Recurring(f.r); err != nil {
		return err
	}
	if f.budgetRecurring, err = kernelread.RecurringWithRemoved(f.r); err != nil {
		return err
	}
	if f.goals, err = goalbook.All(f.r, f.today); err != nil {
		return err
	}
	f.billsDue = kernelread.ReadBillsDue(f.r, f.now, f.household, f.all, f.budgetRecurring)
	if f.matched, err = kernelread.SpreadMatches(f.r, f.links, f.budgetRecurring); err != nil {
		return err
	}
	f.tasks, err = kernel.List(f.r, kernel.Tasks)
	return err
}

// payDebts works out the goals that pay off a debt, with the balances that others ask for too. When not
// all of those can be worked out, they are left to whoever needs one, who says then what is wrong.
func (f *facts) payDebts() (err error) {
	if whole, wrong := ledger.BalancesThrough(f.household, f.all, f.today); wrong == nil {
		f.bals, f.balDone = whole, true
	}
	f.goals, err = goalplan.WithDebts(f.goals, f.household, f.bals, f.all, f.rates, f.today)
	return err
}

// between keeps the transactions dated in [start, end) that have an exchange rate, and lists the
// currencies of those that have none and would have counted as income or spending.
func (f *facts) between(netted budgeting.NettedLedger, start, end time.Time) (budgeting.NettedLedger, []string) {
	return ledger.ConvertibleBetween(netted, f.rates, start, end)
}

// categoryName returns a category's name, empty when it has none.
func (f *facts) categoryName(id string) string {
	for _, category := range f.categories {
		if category.ID == id {
			return category.Name
		}
	}
	return ""
}

// setupSteps tells which steps the household has taken, whoever is in view.
func (f *facts) setupSteps() (Setup, error) {
	dismissed, _, err := kernel.Value(f.r, kernel.SettingValues, keySetupDismissed)
	done := make(map[setup.First]bool)
	for _, step := range setup.FirstSteps(f.household, len(f.all), budgeting.InForce(len(f.budgets), f.method, f.everyday, f.today), len(f.goals)) {
		done[step.ID] = step.Done
	}
	return Setup{
		Account: done[setup.FirstAccount], Transaction: done[setup.FirstTransaction],
		Budget: done[setup.FirstBudget], Goal: done[setup.FirstGoal],
		Dismissed: dismissed == "1", AllArchived: setup.AllArchived(f.household),
	}, err
}
