// SPDX-License-Identifier: MIT

package budgets

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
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
	// Fixed is the part of Total that Max cannot change. That includes the days of a week that began in the
	// month before.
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
	// Spent is what was spent in Proposal.SpentIn; nil without an exchange rate, or when the records do not
	// have that month from its first day on. Current is the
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
	// lastMonth is what is on record for the month of spentIn.
	lastMonth budgeting.NettedLedger
}

// planRow is a row with the record behind it.
type planRow struct {
	ProposalRow
	budget    domain.Budget
	stamp     kernel.Stamp
	usual     *money.Money
	savedBase money.Money
	settled   int64 // see planner.settledOf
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
		row := planRow{budget: b, stamp: stamp, savedBase: v.Status.Base, ProposalRow: ProposalRow{ID: b.ID, Name: b.Name, Included: true, Period: Period(budgeting.RhythmOn(b, p.changesFrom(b)))}}
		start, end := budgeting.RangeOn(b, p.changesFrom(b), p.weekStart, p.payday)
		if row.Current, err = latestBaseInMonth(b, p.month, p.weekStart, p.payday); err != nil {
			return err
		}
		row.Running = start.Before(p.month) && end.After(p.to)
		if err := p.add(row, needs, v.Covers, &problems); err != nil {
			return err
		}
	}
	all, err := kernelread.LiveBudgets(r)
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
	from := p.spentIn() // a complete month, so nothing in it is dated after today
	to := dateutil.AddMonths(from, 1)
	if p.lastMonth == nil {
		p.lastMonth = budgeting.NettedLedger(booked(*p.figures.Ledger, from, to))
	}
	spent, err := budgeting.SpentRollup(row.budget, p.lastMonth, from, to, p.rates, covers)
	if err == nil && p.recorded(from) {
		complete := true
		if !row.budget.IsSaving() && !row.budget.TrackingOnly {
			cb := row.budget
			cb.CategoryIDs = budgeting.ScopeOf(row.budget, covers).CategoryIDs
			allBills := slices.Concat(p.figures.Recurring, p.unratedBills)
			also, alsoErr := budgeting.AlsoGone(cb, allBills, p.lastMonth, p.figures.Known(), from, to, p.now, spent.Currency, p.rates)
			switch {
			case currency.NoRate(alsoErr):
				complete = false
				row.Missing = p.missing(append(row.Missing, noRateIn(alsoErr)...))
			case alsoErr != nil:
				return alsoErr
			default:
				if spent, err = spent.Add(also); err != nil {
					return err
				}
			}
		}
		if complete {
			row.Spent = &spent
		}
	} else if currency.NoRate(err) {
		row.Missing = p.missing(append(row.Missing, noRateIn(err)...))
	} else if err != nil {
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
	if row.settled, err = p.settledOf(row); err != nil {
		return err
	}
	row.CanTakeRest = !row.Running && len(row.Missing) == 0 && budgeting.MonthlyIn(row.budget, p.month) && code == p.base && budgeting.ActiveOn(row.budget, p.month)
	p.rows = append(p.rows, row)
	return nil
}

// free reports whether a start and a maximum may change a row.
func (r planRow) free() bool { return r.Included && !r.Kept && !r.Running && len(r.Missing) == 0 }

// within returns the highest amount of a budget that adds no more than monthly, in the base currency, to what
// is settled in the month. It accounts for cadence, exchange rate, and a budget or an amount that only begins
// within the month.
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
	if own, err = budgeting.PeriodEquivalent(own, domain.PeriodMonthly, budgeting.RhythmOn(b, p.changesFrom(b))); err != nil {
		return out, err
	}
	activeStart, active := budgeting.ActiveRange(b, p.month, p.to)
	if from := p.amountStart(b); !row.New && from.After(activeStart) {
		activeStart = from
	}
	if active && activeStart.After(p.month) {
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
	most, err := money.Add(monthly, row.settled)
	if err != nil {
		return out, err
	}
	got, err := p.rowMonthlyWith(row, own)
	if err != nil {
		return out, err
	}
	if got <= most {
		return own, nil
	}
	// Binary search [0, own) for the largest amount whose monthly contribution is <= most.
	lo, hi := int64(0), own.Amount
	for lo+1 < hi {
		mid := lo + (hi-lo)/2
		mGot, err := p.rowMonthlyWith(row, money.New(mid, own.Currency))
		if err != nil {
			return out, err
		}
		if mGot <= most {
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
		if budgeting.MonthlyIn(row.budget, p.month) && row.budget.Limit.Currency == p.base && budgeting.ActiveOn(row.budget, p.month) {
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
		used += monthly - row.settled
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
			target -= row.settled
			monthly -= row.settled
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
