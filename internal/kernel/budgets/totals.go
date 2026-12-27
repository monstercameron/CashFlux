// SPDX-License-Identifier: MIT

package budgets

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/budgetplan"
	"github.com/monstercameron/CashFlux/internal/budgetview"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

// totals fills in everything about a page that is not one budget.
func (p picture) totals(r kernel.Reader, page *Page) error {
	if err := p.spending(page); err != nil {
		return err
	}
	if err := p.income(r, page); err != nil {
		return err
	}
	if err := p.savings(r, page); err != nil {
		return err
	}
	if p.method() == budgeting.MethodFlex {
		if err := p.pool(r, page); err != nil {
			return err
		}
	}
	return unassigned(page)
}

// spending adds up the plan and what was spent. A transaction without an exchange rate is left out
// of the sums and its currency is named with the sum it belongs to.
func (p picture) spending(page *Page) error {
	var plans []budgeting.Status
	var planCodes, spentCodes, unbudgetedCodes []string
	for _, v := range p.views {
		if v.Budget.TrackingOnly {
			v.Budget.Limit, v.Budget.LimitHistory = money.Zero(v.Budget.Limit.Currency), nil // It has no plan.
		}
		plans = append(plans, budgeting.Status{Budget: v.Budget})
		if !v.Budget.IsSaving() {
			planCodes = append(planCodes, v.Budget.Limit.Currency)
		}
	}
	planned, _, planIssues := budgetview.WindowPlan(plans, p.from, p.to, p.rates)
	if err := nonRateIssueErr(planIssues); err != nil {
		return err
	}
	page.Planned = kernel.Total{Amount: money.New(planned, p.base), Missing: p.missing(planCodes)}

	until := budgeting.CountedUntil(p.from, p.to, p.now)
	unrated := p.unratedTxns
	inView := make([]domain.Budget, len(p.views))
	for i, v := range p.views {
		inView[i] = v.Budget
	}
	seen, counted := budgeting.CoverageOf(inView, p.figures.Categories), budgeting.CoverageOf(p.inPlan, p.figures.Categories)
	for _, t := range unrated {
		if (!t.IsExpense() && !t.IsMoneyBack()) || !t.CountsInReports() || !dateutil.InRange(t.Date, p.from, until) {
			continue
		}
		parts := []*domain.CategorySplit{nil}
		if t.HasSplits() {
			parts = parts[:0]
			for i := range t.Splits {
				parts = append(parts, &t.Splits[i])
			}
		}
		for _, part := range parts {
			if seen.Counts(t, part) {
				spentCodes = append(spentCodes, t.Amount.Currency)
			}
			if !counted.Counts(t, part) {
				unbudgetedCodes = append(unbudgetedCodes, t.Amount.Currency)
			}
		}
	}
	spent := budgetview.PrepareSummarySpending(budgetview.SummarySpendingInput{
		Ledger: p.ratedMonth, Categories: p.figures.Categories, Statuses: plans,
		Start: p.from, End: p.to, Now: dateutil.WallClockUTC(p.now), Rates: p.rates, Base: p.base,
	})
	if !spent.Known {
		return issueErr(spent.Issues, "sum selected-period budget spending")
	}
	if err := nonRateIssueErr(spent.Issues); err != nil {
		return err
	}
	page.Spent = kernel.Total{Amount: spent.Amount, Missing: p.missing(spentCodes)}
	rest, err := budgeting.ComputeUnbudgeted(p.inPlan, p.figures.Categories, p.ratedMonth, p.from, until, p.rates)
	if err != nil {
		return err
	}
	page.Unbudgeted = kernel.Total{Amount: money.New(rest.Total.Amount, p.base), Missing: p.missing(unbudgetedCodes)}
	icon := p.icons()
	for _, c := range rest.Categories {
		page.Untracked = append(page.Untracked, Untracked{
			CategoryID: c.CategoryID, Name: c.Name, Icon: icon(c.CategoryID), Spent: c.Amount, FromGoals: c.FromGoals, PassedOver: p.passedOver(c.CategoryID),
		})
	}
	return nil
}

// passedOver lists the budgets for a category that did not count what was spent there.
func (p picture) passedOver(categoryID string) []PassedOver {
	var out []PassedOver
	for _, b := range p.all {
		if categoryID == "" || !categorytree.DescendantsOfAll(p.figures.Categories, b.TrackedCategoryIDs())[categoryID] {
			continue
		}
		row := PassedOver{BudgetID: b.ID, Name: b.Name}
		switch {
		case b.IsSaving():
			row.Why = SavesUp
		case !p.started(b):
			row.Why, row.From = StartsLater, dateutil.DayStart(b.EffectiveFrom)
		case b.Scope == domain.ScopeIndividual:
			row.Why, row.OwnerName = OwnersOnly, p.members[b.OwnerID]
		default:
			continue // It counted its part of the category.
		}
		out = append(out, row)
	}
	slices.SortFunc(out, func(a, b PassedOver) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.BudgetID, b.BudgetID))
	})
	return out
}

// fromGoals returns how much of what a budget spent was paid for by goals.
func (p picture) fromGoals(v budgeting.ViewBudget) (money.Money, error) {
	if !p.hasGoalPaid || v.Budget.IsSaving() {
		return money.Zero(v.Status.Spent.Currency), nil
	}
	activeStart, active := budgeting.ActiveRange(v.Budget, v.Start, v.End)
	if !active {
		return money.Zero(v.Status.Spent.Currency), nil
	}
	sum, err := budgeting.SpentRollup(v.Budget, p.goalPaid, activeStart, budgeting.CountedUntil(v.Start, v.End, p.now), p.rates, v.Covers)
	if sum.Amount > v.Status.Spent.Amount {
		sum = v.Status.Spent // A bill that is spread over months counts with its part of this one.
	}
	return sum, err
}

// income fills in what the plan counts on and what has come in.
func (p picture) income(r kernel.Reader, page *Page) error {
	basis := budgeting.ViewIncomeBasis{
		Mode: p.prefs.BudgetIncomeMode, PaycheckMin: p.prefs.BudgetPaycheckMinMinor, Fixed: p.prefs.MonthlyIncomeMinor,
		CategoryIDs: p.prefs.BudgetIncomeCategoryIDs, AverageMonths: p.prefs.BudgetIncomeAvgMonths,
	}
	period := p.figures.Period
	period.Anchor = p.day
	if page.Phase == Future {
		// The months before a future one have not happened, so its income is estimated from today.
		period.Anchor = dateutil.DayStart(p.now)
	}
	if basis.Mode == budgeting.IncomeModeCategories && len(basis.CategoryIDs) > 0 {
		page.IncomeCategoriesGone = budgeting.MissingIncomeCategories(p.figures.Categories, basis.CategoryIDs)
	}
	resolve := func(transactions []domain.Transaction) (int64, error) {
		return budgeting.ResolveViewIncome(basis, transactions, p.figures.Categories, period, p.base, p.rates)
	}
	ledger := *p.figures.Ledger
	monthly, err := resolve(ledger)
	if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
		until, _ := budgeting.PeriodRange(domain.PeriodMonthly, period.Anchor, p.weekStart)
		since := dateutil.AddMonths(until, -max(1, basis.AverageMonths))
		page.Income.Missing = p.unratedIncome(ledger, since, until)
		monthly, err = resolve(p.ratedTxns)
	}
	if errors.Is(err, budgeting.ErrMissingIncomeCategories) {
		monthly, err = 0, nil
	}
	if err != nil {
		return err
	}
	if page.Income.Amount, err = p.scaled(money.New(monthly, p.base)); err != nil {
		return err
	}
	inView := lookback.Period{From: p.from, To: lastDay(p.to)}
	book, err := lookback.New(p.figures.Transactions, p.links, p.rates, p.now, lookback.Asked{From: inView.From, To: inView.To})
	if err != nil {
		return err
	}
	flow, err := book.Flow(inView)
	if err != nil {
		return err
	}
	page.Received = kernel.Total{Amount: flow.In.Amount, Missing: flow.In.NoRate}
	scope, err := book.Scope(inView)
	page.Corrected, page.CorrectedAmount = scope.Corrected, kernel.Total{Amount: scope.CorrectedSum.Amount, Missing: scope.CorrectedSum.NoRate}
	return err
}

func (p picture) unratedIncome(transactions []domain.Transaction, from, to time.Time) []string {
	var codes []string
	for _, t := range transactions {
		if t.IsIncome() && !t.IsMoneyBack() && t.CountsInReports() && dateutil.InRange(t.Date, from, to) {
			codes = append(codes, t.Amount.Currency)
		}
	}
	return p.missing(codes)
}

// scaled turns an amount per month into one for the days in view.
func (p picture) scaled(monthly money.Money) (money.Money, error) {
	return budgetplan.ScaleMonthlyIncome(monthly, p.from, p.to)
}

// savings fills in what is saved, and the leftover that is added to the income.
func (p picture) savings(r kernel.Reader, page *Page) error {
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return err
	}
	allGoals, err := kernel.List(r, kernel.Goals)
	if err != nil {
		return err
	}
	var accountSaved, carried []money.Money
	var savingPlans []budgeting.Status
	var savedMissing, carriedMissing []string
	for _, a := range budgetview.SavingsAccounts(accounts, allGoals, p.member, p.day, p.base, p.rates) {
		row := SavingsAccount{
			ID: a.AccountID, Name: a.Name, Type: a.Type, Monthly: money.New(a.Monthly, a.Currency),
			GoalID: a.GoalID, GoalName: a.GoalName, GoalReached: a.GoalComplete,
		}
		if a.SyncCurrency != "" {
			match := money.New(a.SyncMinor, a.SyncCurrency)
			row.Match, row.Matched = &match, a.Synced
		}
		page.Savings = append(page.Savings, row)
		accountSaved = append(accountSaved, row.Monthly)
	}
	for _, v := range p.views {
		carried = append(carried, money.New(v.PooledRollover, p.base))
		if hasPooledRolloverRateIssue(v.Issues) {
			carriedMissing = append(carriedMissing, p.own(v.Budget).UnratedLeftover(v)...)
		}
		if !v.Budget.IsSaving() {
			continue
		}
		if !v.Valid {
			savedMissing = append(savedMissing, p.figures.Unrated(v)...)
			continue
		}
		if !v.Budget.TrackingOnly && v.Status.Base.Currency != "" {
			savingPlans = append(savingPlans, budgeting.Status{Budget: v.Budget})
		}
	}
	savingBudgetWindow, _, savingIssues := budgetview.SavingWindowPlan(savingPlans, p.from, p.to, p.rates)
	if err := nonRateIssueErr(savingIssues); err != nil {
		return err
	}
	savingBudgetsTotal := kernel.Total{Amount: money.New(savingBudgetWindow, p.base), Missing: p.missing(savedMissing)}
	funds, fundsMissing, err := p.sinkingFundNeeds(allGoals)
	if err != nil {
		return err
	}
	goalParts, waiting, goalsMissing, err := p.goalNeeds(r, page.Savings)
	if err != nil {
		return err
	}
	accountsTotal, err := p.sum(r, accountSaved)
	if err != nil {
		return err
	}
	if accountsTotal.Amount, err = p.scaled(accountsTotal.Amount); err != nil {
		return err
	}
	if page.Saved, err = join(accountsTotal, savingBudgetsTotal); err != nil {
		return err
	}
	if page.Funds, err = p.sum(r, funds); err != nil {
		return err
	}
	page.Funds.Missing = p.missing(append(page.Funds.Missing, fundsMissing...))
	if page.Goals, err = p.sum(r, goalParts); err != nil {
		return err
	}
	page.Goals.Missing = p.missing(append(page.Goals.Missing, goalsMissing...))
	if page.Waiting, err = p.sumOf(r, waiting); err != nil {
		return err
	}
	if page.CarriedIn, err = p.sum(r, carried); err != nil {
		return err
	}
	page.CarriedIn.Missing = p.missing(append(page.CarriedIn.Missing, carriedMissing...))
	return p.scaleSavings(page, savingBudgetsTotal)
}

func (p picture) scaleSavings(page *Page, savingTotal kernel.Total) error {
	var err error
	planned := page.Planned
	if planned.Amount.Currency == "" {
		planned.Amount = money.Zero(p.base)
	}
	if page.Budgeted, err = join(planned, savingTotal); err != nil {
		return err
	}
	if page.Goals.Amount, err = p.scaled(page.Goals.Amount); err != nil {
		return err
	}
	page.Funds.Amount, err = p.scaled(page.Funds.Amount)
	return err
}

func hasPooledRolloverRateIssue(issues []budgeting.ViewIssue) bool {
	for _, issue := range issues {
		if (issue.Operation == "evaluate pooled rollover" || issue.Operation == "convert pooled rollover") && isRateErr(issue.Err) {
			return true
		}
	}
	return false
}

// sinkingFundNeeds returns what the sinking funds in the view ask for in a month.
func (p picture) sinkingFundNeeds(allGoals []domain.Goal) (funds []money.Money, missing []string, err error) {
	for _, goal := range allGoals {
		if !goal.IsSinkingFund || goal.Archived || !domain.InViewOf(goal.OwnerID, p.member) {
			continue
		}
		need := goals.EvaluateGoal(goal, goals.TaskSummary{}, p.rates, p.now)
		if need.Err != nil {
			if !isRateErr(need.Err) {
				return nil, nil, need.Err
			}
			if len(need.Coverage.UnavailableCurrencies) > 0 {
				missing = append(missing, need.Coverage.UnavailableCurrencies...)
			} else if goal.TargetAmount.Currency != "" {
				missing = append(missing, goal.TargetAmount.Currency)
			}
			continue
		}
		if need.HasMonthlyNeeded {
			funds = append(funds, need.MonthlyNeeded)
		}
	}
	return funds, missing, nil
}

// unclaimed is what arrived and is set aside for no goal, and the currencies that keep something out of it.
type unclaimed struct {
	amounts []money.Money
	noRate  []string
}

func (p picture) sumOf(r kernel.Reader, waiting unclaimed) (kernel.Total, error) {
	total, err := p.sum(r, waiting.amounts)
	total.Missing = p.missing(append(total.Missing, waiting.noRate...))
	return total, err
}

// goalNeeds returns what active financial goals still ask for this month beyond the saving that is planned for
// them and still to come, using the same saving.Read goal calculation as Home, Goals, and Allocate. What has
// arrived lowers what a goal needs once it is set aside for it; until then it is waiting.
func (p picture) goalNeeds(r kernel.Reader, plans []SavingsAccount) (asks []money.Money, waiting unclaimed, missing []string, err error) {
	fail := func(err error) ([]money.Money, unclaimed, []string, error) { return nil, unclaimed{}, nil, err }
	comes, arrived, err := p.stillComes(plans)
	if err != nil {
		return fail(err)
	}
	book, err := saving.Read(r, p.now)
	if err != nil {
		return fail(err)
	}
	if waiting.amounts, waiting.noRate, err = p.waiting(book, arrived); err != nil {
		return fail(err)
	}
	for _, g := range book.Goals {
		if !g.Active() {
			continue
		}
		if !domain.InViewOf(g.OwnerID, p.member) {
			continue
		}
		if !g.Known() {
			missing = append(missing, g.Missing...)
			continue
		}
		if !g.Needs.IsPositive() {
			continue
		}
		inBase, err := p.rates.Convert(g.Needs, p.base)
		if isRateErr(err) {
			missing = append(missing, g.Needs.Currency)
			continue
		}
		if err != nil {
			return fail(err)
		}
		if extra := inBase.Amount - max(comes[g.ID], 0); extra > 0 {
			asks = append(asks, money.New(extra, p.base))
		}
	}
	return asks, waiting, missing, nil
}

// sum adds amounts up, naming the currencies it could not convert.
func (p picture) sum(r kernel.Reader, amounts []money.Money) (kernel.Total, error) {
	summer, err := kernel.NewSummer(r)
	if err != nil {
		return kernel.Total{}, err
	}
	for _, amount := range amounts {
		if err := summer.Add(amount); err != nil {
			return kernel.Total{}, err
		}
	}
	return summer.Total(), nil
}

// pool works out the flex method's picture.
func (p picture) pool(r kernel.Reader, page *Page) error {
	allowed, err := p.everydayAmount(r)
	if err != nil {
		return err
	}
	until := budgeting.CountedUntil(p.from, p.to, p.now) // what is dated after today is not spent yet (#144)
	booked, _ := split(*p.figures.Ledger, func(t domain.Transaction) bool { return dateutil.InRange(t.Date, p.from, until) })
	flex, err := budgeting.FlexInput{
		Categories: p.figures.Categories, Ledger: booked, Recurring: slices.Concat(p.figures.Recurring, p.unratedBills), Accounts: p.figures.Accounts,
		Target: allowed.Target.Amount, Rates: p.rates, Start: p.from, End: p.to, StillDue: p.figures.StillDue,
	}.Evaluate()
	if err != nil {
		return err
	}
	pool := allowed
	pool.Target, pool.Spent, pool.Left, pool.Missing = flex.Target, flex.Spent, flex.Remaining, p.missing(flex.Missing)
	icon := p.icons()
	for _, row := range flex.Everyday {
		pool.Everyday = append(pool.Everyday, Untracked{CategoryID: row.CategoryID, Name: row.CategoryName, Icon: icon(row.CategoryID), Spent: row.Spent, Missing: p.missing(row.Missing)})
	}
	for _, row := range flex.Fixed {
		pool.Fixed = append(pool.Fixed, FixedCost{CategoryID: row.CategoryID, Name: row.CategoryName, Icon: icon(row.CategoryID), Expected: row.Expected, Paid: row.Actual, Done: row.Paid, Missing: p.missing(row.Missing)})
	}
	for _, row := range flex.NonMonthly {
		pool.SetAside = append(pool.SetAside, Irregular{CategoryID: row.CategoryID, Name: row.CategoryName, Icon: icon(row.CategoryID), Monthly: row.Accrual, Spent: row.Spent, Missing: p.missing(row.Missing)})
	}
	page.Pool = &pool
	return p.standPool(&pool)
}

// everydayAmount reads what the flex method allows in the days in view.
func (p picture) everydayAmount(r kernel.Reader) (Pool, error) {
	none := money.Zero(p.base)
	plan, err := kernelread.FlexPlan(r, p.household)
	if err != nil {
		return Pool{}, err
	}
	for day := dateutil.MonthStart(p.from); day.Before(p.to); day = dateutil.AddMonths(day, 1) {
		for _, amount := range []money.Money{plan.In(day), plan.UsualIn(day)} {
			if !p.rated(amount.Currency) {
				return Pool{Target: none, Monthly: none, Usual: none, NoRate: amount.Currency}, nil
			}
		}
	}
	pool := Pool{}
	if pool.Target, err = plan.Over(p.from, p.to, plan.In, p.rates); err != nil {
		return Pool{}, err
	}
	if pool.Monthly, err = p.rates.ToBase(plan.In(p.from)); err != nil {
		return Pool{}, err
	}
	pool.Usual, err = p.rates.ToBase(plan.UsualIn(p.from))
	pool.OnlyNow = pool.Monthly != pool.Usual
	return pool, err
}

// unassigned works out how much of the income has no job yet.
func unassigned(page *Page) error {
	if len(page.IncomeCategoriesGone) > 0 && page.Income.Amount.IsZero() {
		return nil
	}
	for _, total := range []kernel.Total{page.Income, page.CarriedIn, page.Planned, page.Saved} {
		if !total.Complete() {
			return nil
		}
	}
	free, err := page.Income.Amount.Add(page.CarriedIn.Amount)
	if err != nil || !free.IsPositive() {
		return err
	}
	for _, used := range []kernel.Total{page.Planned, page.Saved} {
		if free, err = free.Sub(used.Amount); err != nil {
			return err
		}
	}
	page.Unassigned = &free
	return nil
}

func isRateErr(err error) bool {
	return errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate)
}

func nonRateIssueErr(issues []budgeting.ViewIssue) error {
	for _, issue := range issues {
		if issue.Err != nil && !isRateErr(issue.Err) {
			return issue.Err
		}
	}
	return nil
}

func issueErr(issues []budgeting.ViewIssue, fallback string) error {
	for _, issue := range issues {
		if issue.Err != nil {
			return issue.Err
		}
	}
	return fmt.Errorf("%s", fallback)
}
