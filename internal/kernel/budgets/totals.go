// SPDX-License-Identifier: MIT

package budgets

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/budgetplan"
	"github.com/monstercameron/CashFlux/internal/budgetview"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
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
	var err error
	if page.Once, err = p.changedOnce(r, p.inView()); err != nil {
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
		if budgeting.Unusable(v.Budget) != nil {
			continue
		}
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
	usableView, _ := split(p.inView(), func(b domain.Budget) bool { return budgeting.Unusable(b) == nil })
	usablePlan, _ := split(p.inPlan, func(b domain.Budget) bool { return budgeting.Unusable(b) == nil })
	seen, counted := budgeting.CoverageOf(usableView, p.figures.Categories), budgeting.CoverageOf(usablePlan, p.figures.Categories)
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
			if budgeting.BelongsTo(p.member, t, part) && !counted.Counts(t, part) {
				unbudgetedCodes = append(unbudgetedCodes, t.Amount.Currency)
			}
		}
	}
	spent := budgetview.PrepareSummarySpending(budgetview.SummarySpendingInput{
		Ledger: p.ratedMonth, Categories: p.figures.Categories, Statuses: plans,
		Start: p.from, End: p.to, Now: p.now, Rates: p.rates, Base: p.base,
	})
	if !spent.Known {
		return issueErr(spent.Issues, "sum selected-period budget spending")
	}
	if err := nonRateIssueErr(spent.Issues); err != nil {
		return err
	}
	page.Spent = kernel.Total{Amount: spent.Amount, Missing: p.missing(spentCodes)}
	rest, err := budgeting.ComputeUnbudgetedOf(p.member, usablePlan, p.figures.Categories, p.ratedMonth, p.from, until, p.rates)
	if err != nil {
		return err
	}
	var openBills []budgeting.OpenDebtBill
	if page.Phase == Current {
		for _, v := range p.views {
			if v.Budget.IsSaving() || v.Budget.TrackingOnly || !v.Valid {
				continue
			}
			for _, item := range v.Committed.Items {
				if item.Smoothed || !item.Amount.IsPositive() {
					continue
				}
				openBills = append(openBills, budgeting.OpenDebtBill{RecurringID: item.RecurringID, Due: item.Due, Amount: item.Amount})
			}
		}
	}
	if rest, err = budgeting.WithoutCoveredDebtChargesWithOpen(rest, p.member, usablePlan, p.figures.Categories, p.figures.Recurring, openBills, p.ratedMonth, p.figures.Known(), p.from, until, p.rates); err != nil {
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

// countsOn is how the income a plan counts on is worked out.
func (p picture) countsOn() budgeting.ViewIncomeBasis {
	return budgeting.ViewIncomeBasis{
		Mode: p.prefs.BudgetIncomeMode, PaycheckMin: p.prefs.BudgetPaycheckMinMinor, Fixed: p.prefs.MonthlyIncomeMinor,
		CategoryIDs: p.prefs.BudgetIncomeCategoryIDs, AverageMonths: p.prefs.BudgetIncomeAvgMonths, Began: p.began,
	}
}

// incomeDay is the day before whose month the income is looked at. The months before a future one have not
// happened, so its income is estimated from today.
func (p picture) incomeDay(phase Phase) time.Time {
	if phase == Future {
		return dateutil.DayStart(p.now)
	}
	return p.day
}

// income fills in what the plan counts on and what has come in. The income of the household is shared out by the
// budgets of everybody, so the page of one member compares nothing with it and only says what came in for them.
func (p picture) income(r kernel.Reader, page *Page) error {
	page.Income.Amount = money.Zero(p.base)
	if p.member == "" {
		if err := p.expects(page); err != nil {
			return err
		}
	}
	return p.received(page)
}

// expects fills in the income that the plan counts on.
func (p picture) expects(page *Page) error {
	basis, period := p.countsOn(), p.figures.Period
	period.Anchor = p.incomeDay(page.Phase)
	if basis.Mode == budgeting.IncomeModeCategories && len(basis.CategoryIDs) > 0 {
		page.IncomeCategoriesGone = budgeting.MissingIncomeCategories(p.figures.Categories, basis.CategoryIDs)
	}
	resolve := func(transactions []domain.Transaction) (int64, error) {
		return budgeting.ResolveViewIncome(basis, transactions, p.figures.Categories, period, p.base, p.rates)
	}
	ledger := *p.figures.Ledger
	monthly, err := resolve(ledger)
	if currency.NoRate(err) {
		since, until, _ := basis.Months(ledger, period.Anchor)
		page.Income.Missing = p.unratedIncome(ledger, since, until)
		monthly, err = resolve(p.ratedTxns)
	}
	if errors.Is(err, budgeting.ErrMissingIncomeCategories) {
		monthly, err = 0, nil
	}
	if err != nil {
		return err
	}
	page.Income.Amount, err = p.scaled(money.New(monthly, p.base))
	return err
}

// received fills in what came in during the days in view, and which balances were corrected.
func (p picture) received(page *Page) error {
	inView := lookback.Period{From: p.from, To: lastDay(p.to)}
	asked := lookback.Asked{From: inView.From, To: inView.To}
	if p.member != "" {
		accounts := make(map[string]domain.Account, len(p.figures.Accounts))
		for _, account := range p.figures.Accounts {
			accounts[account.ID] = account
		}
		asked.Line = func(t domain.Transaction, line counted.Line) bool {
			return t.LineBelongsTo(line.Split, accounts[t.AccountID], p.member)
		}
	}
	book, err := lookback.New(p.figures.Transactions, p.links, p.rates, p.now, asked)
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
	debts, err := p.bills.Debts()
	if err != nil {
		return err
	}
	book, err := saving.ReadFrom(r, p.moment, debts)
	if err != nil {
		return err
	}
	if page.Short, err = p.cashShort(book); err != nil {
		return err
	}
	var accountSaved []money.Money
	var savingPlans []budgeting.Status
	var savedMissing []string
	for _, a := range budgetview.SavingsAccounts(book.Accounts, book.All, p.member, p.day, p.base, p.rates) {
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
	needs, err := p.goalNeeds(book, page.Savings)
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
	if page.Funds, err = p.sum(r, needs.funds); err != nil {
		return err
	}
	page.Funds.Missing = p.missing(append(page.Funds.Missing, needs.fundsMissing...))
	if page.Goals, err = p.sum(r, needs.goals); err != nil {
		return err
	}
	page.Goals.Missing = p.missing(append(page.Goals.Missing, needs.goalsMissing...))
	if page.Waiting, err = p.sumOf(r, needs.waiting); err != nil {
		return err
	}
	if page.CarriedIn, err = p.carriedIn(r); err != nil {
		return err
	}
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

// carriedIn is what the month before handed on to the income of this one, exactly as Closing says it,
// plus what had stayed in budgets that stopped carrying it or ended by this month. In the view of
// one member, or when leftovers are not pooled, it is nothing.
func (p picture) carriedIn(r kernel.Reader) (kernel.Total, error) {
	if !p.pooled || p.member != "" {
		return kernel.Total{Amount: money.Zero(p.base)}, nil
	}
	month := dateutil.MonthStart(dateutil.DayStart(p.day))
	end, err := p.monthEnd(r, dateutil.AddMonths(month, -1), month)
	if err != nil {
		return kernel.Total{}, err
	}
	released, err := p.releasedCarry(month)
	if err != nil {
		return kernel.Total{}, err
	}
	sum, err := end.goes.Amount.Add(released.Amount)
	if err != nil {
		return kernel.Total{}, err
	}
	return kernel.Total{Amount: sum, Missing: p.missing(append(end.goes.Missing, released.Missing...))}, nil
}

// releasedCarry is what had stayed in budgets that no longer carry it into this month:
// either they stopped carrying in this month or period, or they ended by this month's first day.
func (p picture) releasedCarry(month time.Time) (kernel.Total, error) {
	next := dateutil.AddMonths(month, 1)
	sum := money.Zero(p.base)
	var missing []string
	for _, b := range p.all {
		if b.IsSaving() || b.TrackingOnly || budgeting.Unusable(b) != nil {
			continue
		}
		if !b.EffectiveFrom.IsZero() && !dateutil.DayStart(b.EffectiveFrom).Before(next) {
			continue
		}
		endedNow := !b.EndedOn.IsZero() && dateutil.DayStart(b.EndedOn).Equal(month)
		if !b.EndedOn.IsZero() && !endedNow {
			continue
		}
		own := p.figures
		own.ShowPrior, own.PeriodIndex = false, nil
		own.Period, _ = p.figures.Period.For(b, p.to)
		curStart, _ := budgeting.RangeOn(b, own.Period.Anchor, p.weekStart, p.payday)

		var prev domain.Budget
		var at time.Time
		if until, was, ok := stoppedCarryIn(b, month, next, curStart, p.figures); ok {
			prev, at = priorCarryBudget(b, until, was), until
		} else if endedNow && p.figures.CarriesOn(b, curStart) {
			prev, at = b, curStart
		} else {
			continue
		}
		prev.EndedOn = time.Time{} // evaluate what b carried before removal ended it
		own.Period.Anchor = at
		v := p.measured(prev, own)
		if !v.Valid {
			missing = append(missing, p.figures.Unrated(v)...)
			continue
		}
		if !v.HasCarry || v.Carry.IsZero() {
			continue
		}
		conv, err := p.rates.Convert(v.Carry, p.base)
		if currency.NoRate(err) {
			missing = append(missing, v.Carry.Currency)
			continue
		}
		if err != nil {
			return kernel.Total{}, err
		}
		if sum, err = sum.Add(conv); err != nil {
			return kernel.Total{}, err
		}
	}
	return kernel.Total{Amount: sum, Missing: p.missing(missing)}, nil
}

func stoppedCarryIn(b domain.Budget, month, next, curStart time.Time, figures budgeting.ViewInput) (time.Time, domain.CarriedOver, bool) {
	if len(b.CarriedUntil) == 0 || figures.CarriesOn(b, curStart) {
		return time.Time{}, domain.CarriedOver{}, false
	}
	var best time.Time
	var bestWas domain.CarriedOver
	var found bool
	for key, was := range b.CarriedUntil {
		day, err := time.Parse(time.DateOnly, key)
		if err != nil || day.After(curStart) {
			continue
		}
		if !day.Equal(curStart) && !dateutil.InRange(day, month, next) {
			continue
		}
		if !found || day.After(best) {
			best, bestWas, found = day, was, true
		}
	}
	return best, bestWas, found
}

func priorCarryBudget(b domain.Budget, until time.Time, was domain.CarriedOver) domain.Budget {
	key := until.Format(time.DateOnly)
	prev := b
	prev.Rollover = true
	prev.RolloverStart = was.Since
	prev.RolloverCapPeriods = was.CapPeriods
	prev.CarriedUntil = make(map[string]domain.CarriedOver, len(b.CarriedUntil))
	maps.Copy(prev.CarriedUntil, b.CarriedUntil)
	maps.DeleteFunc(prev.CarriedUntil, func(k string, _ domain.CarriedOver) bool { return k >= key })
	if len(prev.CarriedUntil) == 0 {
		prev.CarriedUntil = nil
	}
	return prev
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
	flex, err := budgeting.FlexInput{
		Categories: p.figures.Categories, Ledger: booked(*p.figures.Ledger, p.from, until), Recurring: slices.Concat(p.figures.Recurring, p.unratedBills), Accounts: p.figures.Accounts,
		Target: allowed.Target.Amount, Rates: p.rates, Start: p.from, End: p.to, StillDue: p.figures.StillDue, Asks: p.figures.Asks,
		Given: p.figures.Given, Matched: p.figures.Matched, Earlier: p.figures.Known().Earlier,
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

// unassigned works out how much of the income has no job yet. In the view of one member nobody can say.
func unassigned(page *Page) error {
	if page.MemberID != "" || len(page.IncomeCategoriesGone) > 0 && page.Income.Amount.IsZero() {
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

func nonRateIssueErr(issues []budgeting.ViewIssue) error {
	for _, issue := range issues {
		if issue.Err != nil && !currency.NoRate(issue.Err) {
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
