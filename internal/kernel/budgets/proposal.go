// SPDX-License-Identifier: MIT

package budgets

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// PlanStart says which amounts a proposal starts with.
type PlanStart string

// The ways to start a plan.
const (
	// StartNow keeps the amounts as they are.
	StartNow PlanStart = "now"
	// StartUsual takes what is spent as a rule, see Usual. Budgets that save up keep their amount.
	StartUsual PlanStart = "usual"
	// StartSplit gives half of the income to needs, 30% to wants and 20% to saving, and shares each
	// part by what is spent as a rule. A part without a budget stays unassigned.
	StartSplit PlanStart = "split"
)

// PlanPart is what a budget is for in a split plan.
type PlanPart string

// The parts. An explicit Need/Want mark on a category wins; otherwise a need has a bill, or a
// category that is Fixed or NonMonthly.
const (
	Needs  PlanPart = "needs"
	Wants  PlanPart = "wants"
	Saving PlanPart = "saving"
)

// PlanAsk says how to plan the month of Day.
type PlanAsk struct {
	Day time.Time
	// MemberID limits the budgets to one member's and the shared ones.
	MemberID string
	Start    PlanStart
	// Kept are the amounts a person decided, by the ID of the row, in the budget's own period.
	Kept map[string]money.Money
	// Parts overrides whether spending rows are Needs or Wants in this proposal, by row ID.
	// Saving the resulting Plan persists changed Need/Want marks onto the underlying categories.
	Parts map[string]PlanPart
	// IncludeIDs are the ids of the categories without a budget that get one. Nil lets the kernel
	// choose: all of them when there is no budget yet, otherwise none.
	IncludeIDs []string
	// Max is the most the plan may give out in the month. What is not kept shrinks to fit, all by
	// the same share.
	Max *money.Money
	// RestID is the row that gets what the others leave of the income, or of Max when that is less, so that
	// nothing stays unassigned. It works for rows that CanTakeRest, and one without a budget gets one. An
	// amount in Kept wins.
	RestID string
}

// Proposal is a plan for a month that has not been saved. Its totals are for the month and in the
// household's currency; they are what Page says once the plan is saved.
type Proposal struct {
	Month time.Time
	// SpentIn is the month Row.Spent is about: the last complete one before Month.
	SpentIn time.Time
	// Rows are the budgets and then the categories without one that have spending, each by name.
	Rows []ProposalRow
	// Total is what the plan gives out, saving accounts included, and Accounts their part of it.
	Total, Accounts kernel.Total
	// Fixed is the part of Total that Max cannot change.
	Fixed kernel.Total
	// NoRoom reports that Fixed is more than Max already. The other amounts are then not changed.
	NoRoom bool
	// Income is what the plan counts on, with what is carried in. Unassigned is what is left of it;
	// nil when there is no income or a part of it is missing.
	Income     kernel.Total
	Unassigned *money.Money
	// Plan goes to SavePlan. It holds only what changes.
	Plan Plan
}

// ProposalRow is a budget, or a category without one, in a proposal.
type ProposalRow struct {
	// ID is the budget's, or the category's when New is set.
	ID, Name string
	// New marks a category that no budget counts, Included that it gets one.
	New, Included bool
	Part          PlanPart
	Period        Period
	// Kept reports that a person decided the amount.
	Kept bool
	// Running marks a budget whose period began before the month and goes on after it. It only
	// changes when a person decides so.
	Running bool
	// CanTakeRest reports that PlanAsk.RestID can name the row, and TakesRest that it got what is left.
	CanTakeRest, TakesRest bool
	// Spent is what was spent in Proposal.SpentIn; nil without an exchange rate. Current is the
	// amount as it is, zero for a new budget, and Amount the proposed one, both for one period.
	Spent           *money.Money
	Current, Amount money.Money
	// Missing names the currency without an exchange rate that keeps the amount out of the totals.
	Missing []string
}

// planner works a proposal out.
type planner struct {
	picture
	ask   PlanAsk
	rows  []planRow
	page  Page
	month time.Time
	// accounts is what savings accounts get in the month.
	accounts kernel.Total
}

// planRow is a row with the record behind it.
type planRow struct {
	ProposalRow
	budget    domain.Budget
	stamp     kernel.Stamp
	usual     *money.Money
	savedBase money.Money
	basePart  PlanPart
}

func (s service) Proposal(ctx context.Context, ask PlanAsk) (Proposal, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Proposal, error) {
		if ask.Day.IsZero() {
			ask.Day = s.k.Now()
		}
		month := dateutil.MonthStart(dateutil.DayStart(ask.Day))
		p := planner{ask: ask, month: month}
		var err error
		if p.picture, err = s.picture(r, View{From: month, To: lastDay(dateutil.AddMonths(month, 1)), MemberID: ask.MemberID}); err != nil {
			return Proposal{}, err
		}
		p.page = Page{Phase: p.phase(), Method: Method(p.method())}
		if err := p.income(r, &p.page); err != nil {
			return Proposal{}, err
		}
		if err := p.savings(r, &p.page); err != nil {
			return Proposal{}, err
		}
		var accounts []money.Money
		for _, account := range p.page.Savings {
			accounts = append(accounts, account.Monthly)
		}
		if p.accounts, err = p.sum(r, accounts); err != nil {
			return Proposal{}, err
		}
		if err := p.load(r); err != nil {
			return Proposal{}, err
		}
		if err := p.start(); err != nil {
			return Proposal{}, err
		}
		return p.propose(r)
	})
}

// spentIn is the last complete month before the planned one.
func (p *planner) spentIn() time.Time {
	last := dateutil.AddMonths(p.month, -1)
	if running := dateutil.AddMonths(dateutil.MonthStart(dateutil.DayStart(p.now)), -1); running.Before(last) {
		last = running
	}
	return last
}

// load lists the budgets of the view and the categories without one.
func (p *planner) load(r kernel.Reader) error {
	needs := p.needIndex()
	var problems kernel.Problems
	covered := make(map[string]bool)
	for _, v := range p.views {
		b := v.Budget.WithBaseCurrency(p.base)
		if !b.IsSaving() {
			for id := range v.Covers {
				covered[id] = true
			}
		}
		if b.TrackingOnly {
			continue
		}
		stamp, err := kernel.StampOf(r, kernel.Budgets, b.ID)
		if err != nil {
			return err
		}
		row := planRow{budget: b, stamp: stamp, savedBase: v.Status.Base, ProposalRow: ProposalRow{ID: b.ID, Name: b.Name, Included: true, Period: Period(b.Period)}}
		start, end := budgeting.PeriodRangeAnchored(b.Period, p.month, p.weekStart, p.payday)
		if row.Current, err = latestBaseInMonth(b, p.month, p.weekStart, p.payday); err != nil {
			return err
		}
		row.Running = start.Before(p.month) && end.After(p.to)
		if err := p.add(row, needs, v.Covers, &problems); err != nil {
			return err
		}
	}
	all, err := kernel.List(r, kernel.Budgets)
	if err != nil {
		return err
	}
	budgets := len(p.rows)
	without, err := p.withoutBudget(covered, all)
	if err != nil {
		return err
	}
	for _, c := range without {
		b := domain.Budget{ID: c.ID, Name: c.Name, CategoryID: c.ID, Period: domain.PeriodMonthly, Limit: money.Zero(p.base), Scope: domain.ScopeShared, OwnerID: Shared}
		row := planRow{budget: b, ProposalRow: ProposalRow{ID: c.ID, Name: c.Name, New: true, Period: Monthly, Current: b.Limit}}
		row.Included = c.ID == p.ask.RestID || slices.Contains(p.ask.IncludeIDs, c.ID) || p.ask.IncludeIDs == nil && budgets == 0
		covers := categorytree.DescendantsOfAll(p.figures.Categories, []string{c.ID})
		before := len(p.rows)
		if err := p.add(row, needs, covers, &problems); err != nil {
			return err
		}
		if last := p.rows[before]; last.usual == nil && !last.Kept {
			p.rows = p.rows[:before] // Nothing is spent there, or nobody knows how much.
		}
	}
	byRow := func(a, b planRow) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) }
	slices.SortFunc(p.rows[:budgets], byRow)
	slices.SortFunc(p.rows[budgets:], byRow)
	return problems.Err()
}

// withoutBudget lists the spending categories that no budget counts. One that has spending of its
// own stands for those below it, which its budget would count as well.
func (p *planner) withoutBudget(covered map[string]bool, all []domain.Budget) ([]domain.Category, error) {
	open := make(map[string]domain.Category)
	alone := p.figures
	alone.Categories = nil
	for _, c := range p.figures.Categories {
		if c.Kind != domain.KindExpense || covered[c.ID] || budgeting.IsDuplicateBudget(all, c.ID, string(domain.PeriodMonthly), Shared, "") {
			continue
		}
		own, err := p.usual(domain.Budget{CategoryID: c.ID, Period: domain.PeriodMonthly, Limit: money.Zero(p.base), OwnerID: Shared}, alone)
		if err != nil {
			return nil, err
		}
		if own != nil {
			open[c.ID] = c
		}
	}
	var out []domain.Category
	for _, c := range open {
		below := false
		for id := range open {
			below = below || id != c.ID && categorytree.DescendantsOfAll(p.figures.Categories, []string{id})[c.ID]
		}
		if !below {
			out = append(out, c)
		}
	}
	return out, nil
}

// add completes a row and puts it on the list.
func (p *planner) add(row planRow, needs needInfo, covers map[string]bool, problems *kernel.Problems) error {
	code := row.budget.Limit.Currency
	if !p.rated(code) {
		row.Missing = []string{code}
	}
	row.basePart = needs.basePart(row.budget, covers)
	row.Part = row.basePart
	if override, ok := p.ask.Parts[row.ID]; ok && row.Part != Saving && (override == Needs || override == Wants) {
		row.Part = override
	}
	var err error
	if row.usual, err = p.usual(row.budget, p.figures); err != nil {
		return err
	}
	from := p.spentIn()
	to := dateutil.AddMonths(from, 1)
	spent, err := budgeting.SpentRollup(row.budget, *p.figures.Ledger, from, to, p.rates, covers)
	if err == nil {
		if !row.budget.IsSaving() && !row.budget.TrackingOnly {
			cb := row.budget
			cb.CategoryIDs = budgeting.ScopeOf(row.budget, covers).CategoryIDs
			if paid, pErr := budgeting.PaidByTransferWithAccounts(cb, p.figures.Recurring, *p.figures.Ledger, p.figures.Accounts, from, to, spent.Currency, p.rates); pErr == nil && paid.IsPositive() {
				if sum, addErr := spent.Add(paid); addErr == nil {
					spent = sum
				}
			}
		}
		row.Spent = &spent
	} else if !isRateErr(err) {
		return err
	}
	row.Amount = row.Current
	if kept, ok := p.ask.Kept[row.ID]; ok {
		if kept.Currency != code {
			problems.Add(row.ID, ProblemCurrency, code)
		} else if kept.IsNegative() {
			problems.Add(row.ID, ProblemAmount)
		} else if kept.ExceedsMax() {
			problems.Add(row.ID, ProblemTooLarge)
		}
		row.Kept, row.Amount = true, kept
	}
	row.CanTakeRest = !row.Running && len(row.Missing) == 0 && row.Period == Monthly && code == p.base && budgeting.ActiveOn(row.budget, p.month)
	p.rows = append(p.rows, row)
	return nil
}

// free reports whether a start and a maximum may change a row.
func (r planRow) free() bool { return r.Included && !r.Kept && !r.Running && len(r.Missing) == 0 }

// perMonth returns what an amount of a budget comes to in a month, as Page adds it up.
func (p *planner) perMonth(b domain.Budget, amount money.Money) (int64, error) {
	monthly, err := budgeting.PeriodEquivalent(amount, b.Period, domain.PeriodMonthly)
	if err != nil {
		return 0, err
	}
	monthly, err = p.rates.Convert(monthly, p.base)
	return monthly.Amount, err
}

// within returns the highest amount of a budget that is no more than a monthly one in the base
// currency, accounting for cadence, exchange rate, and mid-month EffectiveFrom proration.
func (p *planner) within(row planRow, monthly int64) (money.Money, error) {
	b := row.budget
	out := money.Zero(b.Limit.Currency)
	if monthly <= 0 {
		return out, nil
	}
	own, err := p.rates.Convert(money.New(monthly, p.base), b.Limit.Currency)
	if err != nil {
		return out, err
	}
	if own, err = budgeting.PeriodEquivalent(own, domain.PeriodMonthly, b.Period); err != nil {
		return out, err
	}
	if activeStart, active := budgeting.ActiveRange(b, p.month, p.to); active && activeStart.After(p.month) {
		monthDays := int64(dateutil.DaysBetween(p.month, p.to))
		activeDays := int64(dateutil.DaysBetween(activeStart, p.to))
		if activeDays > 0 && monthDays > activeDays {
			if scaled, err := money.MulDiv(own.Amount, monthDays, activeDays, money.RoundHalfAwayFromZero); err == nil && scaled <= money.MaxMinor {
				own.Amount = scaled
			} else {
				own.Amount = money.MaxMinor
			}
		}
	}
	got, err := p.rowMonthlyWith(row, own)
	if err != nil {
		return out, err
	}
	if got <= monthly {
		return own, nil
	}
	// Binary search [0, own) for the largest amount whose monthly contribution is <= monthly.
	lo, hi := int64(0), own.Amount
	for lo+1 < hi {
		mid := lo + (hi-lo)/2
		mGot, err := p.rowMonthlyWith(row, money.New(mid, own.Currency))
		if err != nil {
			return out, err
		}
		if mGot <= monthly {
			lo = mid
		} else {
			hi = mid
		}
	}
	return money.New(lo, own.Currency), nil
}

// share gives a monthly total in the base currency to rows by weight. Together they get the total to
// the last unit when one of them is monthly and in the base currency, and never more. With shrink
// set nobody gets more than their weight. See CashFlux.Budgets.fit in formal/lean.
func (p *planner) share(total int64, rows []*planRow, weights []int64, shrink bool) error {
	parts, err := money.Allocate(total, weights)
	if err != nil {
		return err
	}
	var exact []*planRow
	var exactWeights []int64
	var used, weight int64
	for i, row := range rows {
		if row.budget.Period == domain.PeriodMonthly && row.budget.Limit.Currency == p.base && budgeting.ActiveOn(row.budget, p.month) {
			exact, exactWeights, weight = append(exact, row), append(exactWeights, weights[i]), weight+weights[i]
			continue
		}
		if row.Amount, err = p.within(*row, parts[i]); err != nil {
			return err
		}
		monthly, err := p.rowMonthly(*row)
		if err != nil {
			return err
		}
		used += monthly
	}
	switch {
	case weight == 0:
		return nil
	case shrink:
		parts, err = budgeting.FitRest(total, used, exactWeights)
	default:
		parts, err = money.Allocate(total-used, exactWeights)
	}
	if err != nil {
		return err
	}
	for i, row := range exact {
		row.Amount = money.New(parts[i], p.base)
	}
	return nil
}

// incomeKnown reports whether the household's income basis is usable (matches totals.go:unassigned).
func (p *planner) incomeKnown() bool {
	return len(p.page.IncomeCategoriesGone) == 0 || !p.page.Income.Amount.IsZero()
}

// start gives the rows the amounts the plan starts with, and makes them fit.
func (p *planner) start() error {
	if p.ask.Start == StartUsual || p.ask.Start == StartSplit {
		for i := range p.rows {
			if row := &p.rows[i]; row.free() && row.usual != nil && row.Part != Saving {
				row.Amount = *row.usual
			}
		}
	}
	for i := range p.rows {
		if row := &p.rows[i]; row.New && !row.Kept && row.usual != nil {
			row.Amount = *row.usual
		}
	}
	income, err := p.page.Income.Amount.Add(p.page.CarriedIn.Amount)
	if err != nil {
		return err
	}
	if p.ask.Start == StartSplit && p.incomeKnown() && p.page.Income.Complete() && p.page.CarriedIn.Complete() && income.IsPositive() {
		return p.split(income.Amount)
	}
	return nil
}

// split shares the income between the parts of a plan and each part between its budgets.
func (p *planner) split(income int64) error {
	parts := []PlanPart{Needs, Wants, Saving}
	targets, err := money.Allocate(income, []int64{50, 30, 20})
	if err != nil {
		return err
	}
	for i, part := range parts {
		target := targets[i]
		if part == Saving {
			target -= p.accounts.Amount.Amount
		}
		var rows []*planRow
		var weights []int64
		even := true
		for j := range p.rows {
			row := &p.rows[j]
			if row.Part != part || !row.Included || len(row.Missing) > 0 {
				continue
			}
			monthly, err := p.rowMonthly(*row)
			if err != nil {
				return err
			}
			if !row.free() {
				target -= monthly
				continue
			}
			rows, weights, even = append(rows, row), append(weights, monthly), even && monthly == 0
		}
		if len(rows) == 0 {
			continue
		}
		for j := range weights {
			if even {
				weights[j] = 1
			}
		}
		if err := p.share(max(0, target), rows, weights, false); err != nil {
			return err
		}
	}
	return nil
}

// giveRest gives a row what the others leave of the income, or of the maximum when that is less. Without
// knowing both the income and what the others get, it keeps its amount.
func (p *planner) giveRest(row *planRow, income kernel.Total, others int64, known bool) error {
	if !known || !p.incomeKnown() || !income.Complete() || !income.Amount.IsPositive() {
		return nil
	}
	may := income.Amount.Amount
	if p.ask.Max != nil {
		may = min(may, p.ask.Max.Amount)
	}
	rest, err := budgeting.Rest(may, others)
	row.Amount, row.TakesRest = money.New(rest, p.base), true
	return err
}

// propose makes the plan fit and adds it up.
func (p *planner) propose(r kernel.Reader) (Proposal, error) {
	fail := func(err error) (Proposal, error) { return Proposal{}, err }
	out := Proposal{Month: p.month, SpentIn: p.spentIn(), Accounts: p.accounts, Plan: Plan{Day: p.month}}
	var err error
	if out.Income, err = join(p.page.Income, p.page.CarriedIn); err != nil {
		return fail(err)
	}
	fixed, free := p.accounts.Amount.Amount, int64(0)
	var last *planRow // It gets the rest.
	missing := slices.Clone(p.accounts.Missing)
	var rows []*planRow
	var weights []int64
	for i := range p.rows {
		row := &p.rows[i]
		if !row.Included {
			continue
		}
		if len(row.Missing) > 0 {
			missing = append(missing, row.Missing...)
			continue
		}
		if row.ID == p.ask.RestID && row.CanTakeRest && !row.Kept {
			last = row
			continue
		}
		monthly, err := p.rowMonthly(*row)
		if err != nil {
			return fail(err)
		}
		to := &fixed
		if row.free() {
			to, rows, weights = &free, append(rows, row), append(weights, monthly)
		}
		if *to, err = money.Add(*to, monthly); err != nil {
			return fail(err)
		}
	}
	total, err := money.Add(fixed, free)
	if err != nil {
		return fail(err)
	}
	if limit := p.ask.Max; limit != nil {
		if total, err = p.applyMax(limit, fixed, total, rows, weights, &out); err != nil {
			return fail(err)
		}
	}
	missing = p.missing(missing)
	if last != nil {
		if err := p.giveRest(last, out.Income, total, len(missing) == 0); err != nil {
			return fail(err)
		}
		lastMonthly, err := p.rowMonthly(*last)
		if err != nil {
			return fail(err)
		}
		if total, err = money.Add(total, lastMonthly); err != nil {
			return fail(err)
		}
	}
	out.Total = kernel.Total{Amount: money.New(total, p.base), Missing: missing}
	out.Fixed = kernel.Total{Amount: money.New(fixed, p.base), Missing: missing}
	if p.incomeKnown() && out.Income.Amount.IsPositive() && out.Income.Complete() && out.Total.Complete() {
		rest, err := out.Income.Amount.Sub(out.Total.Amount)
		if err != nil {
			return fail(err)
		}
		out.Unassigned = &rest
	}
	p.write(&out)
	if err := p.writeNeeds(r, &out); err != nil {
		return fail(err)
	}
	return out, nil
}

// applyMax enforces an explicit plan ceiling and shrinks flexible rows to fit.
func (p *planner) applyMax(limit *money.Money, fixed, total int64, rows []*planRow, weights []int64, out *Proposal) (int64, error) {
	if err := checkAmount(*limit, p.base); err != nil {
		return 0, err
	}
	if limit.ExceedsMax() {
		var problems kernel.Problems
		problems.Add("amount", ProblemTooLarge)
		return 0, problems.Err()
	}
	out.NoRoom = fixed > limit.Amount
	if !out.NoRoom && total > limit.Amount {
		if err := p.share(limit.Amount-fixed, rows, weights, true); err != nil {
			return 0, err
		}
		shrunk, err := p.monthlyOf(rows)
		if err != nil {
			return 0, err
		}
		total = fixed + shrunk // Not more than the maximum.
	}
	return total, nil
}

// monthlyOf adds up what rows take in a month.
func (p *planner) monthlyOf(rows []*planRow) (int64, error) {
	total := int64(0)
	for _, row := range rows {
		monthly, err := p.rowMonthly(*row)
		if err != nil {
			return 0, err
		}
		if total, err = money.Add(total, monthly); err != nil {
			return 0, err
		}
	}
	return total, nil
}

// write puts the rows into the proposal, and what saving them changes into its plan.
func (p *planner) write(out *Proposal) {
	for _, row := range p.rows {
		out.Rows = append(out.Rows, row.ProposalRow)
		switch {
		case !row.New && row.Amount != row.Current:
			out.Plan.Changes = append(out.Plan.Changes, Change{ID: row.ID, Stamp: row.stamp, Amount: row.Amount})
		case row.New && row.Included && row.Amount.IsPositive():
			out.Plan.New = append(out.Plan.New, Draft{ID: kernel.NewID(), Name: row.Name, OwnerID: Shared, CategoryIDs: []string{row.ID}, Period: Monthly, Amount: row.Amount})
		}
	}
}
