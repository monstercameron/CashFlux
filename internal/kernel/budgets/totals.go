// SPDX-License-Identifier: MIT

package budgets

import (
	"errors"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/budgetplan"
	"github.com/monstercameron/CashFlux/internal/budgetview"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// totals fills in everything about a page that is not one budget.
func (p picture) totals(r kernel.Reader, page *Page) error {
	if err := p.spending(page); err != nil {
		return err
	}
	if err := p.income(page); err != nil {
		return err
	}
	if err := p.savings(r, page); err != nil {
		return err
	}
	if p.method() == budgeting.MethodFlex {
		if err := p.pool(page); err != nil {
			return err
		}
	}
	return unassigned(page)
}

// spending adds up the plan and what was spent. A transaction without an exchange rate is left out
// of the sums and its currency is named with the sum it belongs to.
func (p picture) spending(page *Page) error {
	var plans []budgeting.Status
	var budgets []domain.Budget
	var planCodes, spentCodes, unbudgetedCodes []string
	for _, v := range p.views {
		budgets = append(budgets, v.Budget)
		plans = append(plans, budgeting.Status{Budget: v.Budget})
		if !v.Budget.IsSaving() {
			planCodes = append(planCodes, v.Budget.Limit.Currency)
		}
	}
	planned, _, _ := budgetview.WindowPlan(plans, p.from, p.to, p.rates)
	page.Planned = kernel.Total{Amount: money.New(planned, p.base), Missing: p.missing(planCodes)}

	until := budgeting.UnbudgetedCutoffEnd(p.from, p.to, p.now)
	rated, unrated := split(*p.figures.Ledger, func(t domain.Transaction) bool { return p.rated(t.Amount.Currency) })
	for _, t := range unrated {
		if !t.IsExpense() || !t.CountsInReports() || !dateutil.InRange(t.Date, p.from, until) {
			continue
		}
		if p.budgeted(t) {
			spentCodes = append(spentCodes, t.Amount.Currency)
		} else {
			unbudgetedCodes = append(unbudgetedCodes, t.Amount.Currency)
		}
	}
	spent := budgetview.PrepareSummarySpending(budgetview.SummarySpendingInput{
		Ledger: rated, Categories: p.figures.Categories, Statuses: plans,
		Start: p.from, End: p.to, Now: dateutil.WallClockUTC(p.now), Rates: p.rates, Base: p.base,
	})
	page.Spent = kernel.Total{Amount: spent.Amount, Missing: p.missing(spentCodes)}
	rest, err := budgeting.ComputeUnbudgeted(budgets, p.figures.Categories, rated, p.from, until, p.rates)
	if err != nil {
		return err
	}
	page.Unbudgeted = kernel.Total{Amount: money.New(rest.Total.Amount, p.base), Missing: p.missing(unbudgetedCodes)}
	for _, c := range rest.Categories {
		page.Untracked = append(page.Untracked, Untracked{CategoryID: c.CategoryID, Name: c.Name, Spent: c.Amount})
	}
	return nil
}

// budgeted reports whether a spending budget counts a transaction.
func (p picture) budgeted(t domain.Transaction) bool {
	for _, v := range p.views {
		if !v.Budget.IsSaving() && counts(v, t) {
			return true
		}
	}
	return false
}

// income fills in what the plan counts on and what has come in.
func (p picture) income(page *Page) error {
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
	resolve := func(transactions []domain.Transaction) (int64, error) {
		return budgeting.ResolveViewIncome(basis, transactions, p.figures.Categories, period, p.base, p.rates)
	}
	monthly, err := resolve(p.figures.Transactions)
	if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
		rated, _ := split(p.figures.Transactions, func(t domain.Transaction) bool { return p.rated(t.Amount.Currency) })
		until, _ := budgeting.PeriodRange(domain.PeriodMonthly, period.Anchor, p.weekStart)
		since := dateutil.AddMonths(until, -max(1, basis.AverageMonths))
		page.Income.Missing = p.unratedIncome(p.figures.Transactions, since, until)
		monthly, err = resolve(rated)
	}
	if err != nil {
		return err
	}
	if page.Income.Amount, err = p.scaled(money.New(monthly, p.base)); err != nil {
		return err
	}
	received := money.Zero(p.base)
	for _, t := range *p.figures.Ledger {
		if !t.IsIncome() || !t.CountsInReports() || !dateutil.InRange(t.Date, p.from, p.to) || !p.rated(t.Amount.Currency) {
			continue
		}
		amount, err := p.rates.Convert(t.Amount, p.base)
		if err != nil {
			return err
		}
		if received, err = received.Add(amount); err != nil {
			return err
		}
	}
	page.Received = kernel.Total{Amount: received, Missing: p.unratedIncome(*p.figures.Ledger, p.from, p.to)}
	return nil
}

func (p picture) unratedIncome(transactions []domain.Transaction, from, to time.Time) []string {
	var codes []string
	for _, t := range transactions {
		if t.IsIncome() && t.CountsInReports() && dateutil.InRange(t.Date, from, to) {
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
	var saved, funds, carried []money.Money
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
		saved = append(saved, row.Monthly)
	}
	for _, v := range p.views {
		carried = append(carried, money.New(v.PooledRollover, p.base))
		if v.Budget.IsSaving() && v.Status.Base.Currency != "" {
			monthly, err := budgeting.PeriodEquivalent(v.Status.Base, v.Budget.Period, domain.PeriodMonthly)
			if err != nil {
				return err
			}
			saved = append(saved, monthly)
		}
	}
	for _, goal := range allGoals {
		if !goal.IsSinkingFund || goal.Archived {
			continue
		}
		if need := goals.EvaluateGoal(goal, goals.TaskSummary{}, p.rates, p.now); need.Err == nil && need.HasMonthlyNeeded {
			funds = append(funds, need.MonthlyNeeded)
		}
	}
	if page.Saved, err = p.sum(r, saved); err != nil {
		return err
	}
	if page.Funds, err = p.sum(r, funds); err != nil {
		return err
	}
	if page.CarriedIn, err = p.sum(r, carried); err != nil {
		return err
	}
	if page.Saved.Amount, err = p.scaled(page.Saved.Amount); err != nil {
		return err
	}
	page.Funds.Amount, err = p.scaled(page.Funds.Amount)
	return err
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
func (p picture) pool(page *Page) error {
	target, err := budgeting.FlexTargetForWindow(p.household.FlexBudget, p.from, p.to, p.base)
	if err != nil {
		return err
	}
	rated, _ := split(*p.figures.Ledger, func(t domain.Transaction) bool { return p.rated(t.Amount.Currency) })
	flex, err := budgeting.EvaluateFlex(p.figures.Categories, rated, p.figures.Recurring, target.Amount, p.rates, p.from, p.to)
	if err != nil {
		return err
	}
	pool := Pool{Target: flex.Target, Spent: flex.Spent, Left: flex.Remaining}
	for _, row := range flex.Fixed {
		pool.Fixed = append(pool.Fixed, FixedCost{CategoryID: row.CategoryID, Name: row.CategoryName, Expected: row.Expected, Paid: row.Actual, Done: row.Paid})
	}
	for _, row := range flex.NonMonthly {
		pool.SetAside = append(pool.SetAside, Irregular{CategoryID: row.CategoryID, Name: row.CategoryName, Monthly: row.Accrual, Spent: row.Spent})
	}
	page.Pool = &pool
	return nil
}

// unassigned works out how much of the income has no job yet.
func unassigned(page *Page) error {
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
