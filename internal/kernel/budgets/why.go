// SPDX-License-Identifier: MIT

package budgets

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/budgetview"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/caticon"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payeealias"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
	"github.com/monstercameron/CashFlux/internal/whyover"
)

// shopsShown is how many shops Why lists.
const shopsShown = 5

var reasons = map[whyover.Reason]Reason{
	whyover.ReasonOneCharge: OneShop, whyover.ReasonMoreOften: MoreOften, whyover.ReasonPricier: Pricier,
	whyover.ReasonEarlyPace: TooFast, whyover.ReasonSteady: NoSingleCause,
	whyover.ReasonPaidByTransfer: BillsPaidByTransfer,
}

func (s service) Why(ctx context.Context, id string, day time.Time) (Why, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Why, error) {
		b, err := kernel.Require(r, kernel.Budgets, id)
		if err != nil {
			return Why{}, err
		}
		in, err := s.view(r, day)
		if err != nil {
			return Why{}, err
		}
		in.day = in.day.UTC()
		if !b.EndedOn.IsZero() && !in.day.Before(dateutil.DayStart(b.EndedOn)) {
			return Why{}, kernel.ErrNotFound
		}
		// When opened from an earlier month before the budget starts, show its opening period
		// instead of a synthetic $0 limit that reports spending as over limit.
		if !b.EffectiveFrom.IsZero() {
			if starts := dateutil.DayStart(b.EffectiveFrom); starts.After(in.day) {
				in.day = starts
			}
		}
		// The page's own picture of the budget, so that the two never disagree.
		p, err := s.records(r, View{From: in.day, To: in.day})
		if err != nil {
			return Why{}, err
		}
		aliases, err := kernel.List(r, kernel.PayeeAliases)
		if err != nil {
			return Why{}, err
		}
		if _, err := p.people(r); err != nil {
			return Why{}, err
		}
		view := p.measured(b, p.figures)
		line, err := p.line(r, view)
		if err != nil {
			return Why{}, err
		}
		out, err := p.why(line, view, payeealias.NewResolver(aliases).Resolve)
		if err != nil {
			return Why{}, err
		}
		if out.Form, err = form(r, b, in); err != nil {
			return Why{}, err
		}
		if budgeting.Unusable(b) == nil {
			out.Earlier = p.earlier(view)
			out.EarlierAverage = averageSpent(slices.DeleteFunc(slices.Clone(out.Earlier), func(past PastPeriod) bool {
				return !budgeting.WholePeriod(b, past.From, past.To.AddDate(0, 0, 1), view.Start)
			}))
			if !b.IsSaving() && !b.TrackingOnly {
				if out.Usual, err = in.usual(b, p.figures); err != nil {
					return Why{}, err
				}
			}
			out.OfferUsual = usualWorthOffering(out) && budgeting.WholePeriod(b, view.Start, view.End, view.Start)
		}
		releaseLeft := line.Left
		if view.Valid {
			if left, err := budgeting.StatusLeft(view.Status); err == nil {
				releaseLeft = left
			}
		}
		out.CanRelease = s.k.Allows(kernel.EditRecords) && b.EndedOn.IsZero() && !line.Saving && !b.TrackingOnly && releaseLeft.IsPositive() && dateutil.DayStart(in.now).Before(view.End)
		out.HasPastMonth = b.EndedOn.IsZero() && hasEndedMonth(b, in.now)
		out.Ended = !b.EndedOn.IsZero()
		return out, p.around(r, b, &out)
	})
}

// periodsShown is how many earlier periods Why lists.
const periodsShown = 6

// earlier looks back at the periods before one. A period without figures ends the list, and so does one that
// the records have only a part of.
func (p picture) earlier(v budgeting.ViewBudget) []PastPeriod {
	first := v.Budget.EffectiveFrom
	if first.IsZero() {
		first = v.Start
		hasBill := p.hasRecurringBill(v)
		for _, t := range *p.figures.Ledger {
			if t.Date.Before(first) && (counts(v, t) || hasBill && t.IsTransfer() && t.Amount.IsNegative()) {
				first = t.Date
			}
		}
	}
	in := p.figures
	in.ShowPrior = false
	var out []PastPeriod
	for start := v.Start; len(out) < periodsShown && start.After(first); {
		in.Period.Anchor = lastDay(start)
		before := budgeting.EvaluateViewBudget(v.Budget, in)
		if !before.Valid || !p.recorded(before.Start) {
			break
		}
		st := before.Status.Stands()
		out = append(out, PastPeriod{From: before.Start, To: lastDay(before.End), Limit: st.Limit, Spent: st.Spent, Left: st.Remaining})
		start = before.Start
	}
	return out
}

func (p picture) hasRecurringBill(v budgeting.ViewBudget) bool {
	if v.Budget.IsSaving() || v.Budget.TrackingOnly {
		return false
	}
	for _, r := range p.figures.Recurring {
		if budgeting.CountsBillEver(v.Budget, r, p.figures.Accounts, v.Covers) {
			return true
		}
	}
	return false
}

// averageSpent returns the exact average spent across earlier periods, rounded half away from zero,
// or nil when there are none or their currencies differ.
func averageSpent(periods []PastPeriod) *money.Money {
	if len(periods) == 0 {
		return nil
	}
	code := periods[0].Spent.Currency
	var sum int64
	for _, p := range periods {
		if p.Spent.Currency != code {
			return nil
		}
		next, err := money.Add(sum, p.Spent.Amount)
		if err != nil {
			return nil
		}
		sum = next
	}
	average, err := money.MulDiv(sum, 1, int64(len(periods)), money.RoundHalfAwayFromZero)
	if err != nil {
		return nil
	}
	out := money.New(average, code)
	return &out
}

// usualWorthOffering reports whether Usual is worth offering as a quick update to the
// budget's amount: either more than half of earlier periods went over limit, or the budget is
// currently stressed and usual spending exceeds its base limit.
func usualWorthOffering(why Why) bool {
	if why.Line.Saving || why.Line.TrackingOnly || why.Line.Standing == Unknown {
		return false
	}
	avg := why.Usual
	if avg == nil || !avg.IsPositive() || avg.Currency != why.Line.Base.Currency || avg.Amount == why.Line.Base.Amount {
		return false
	}
	over := 0
	for _, past := range why.Earlier {
		if past.Left.IsNegative() {
			over++
		}
	}
	if len(why.Earlier) > 0 && over*2 > len(why.Earlier) {
		return true
	}
	switch why.Line.Standing {
	case OverLimit, ShortForBills, HeadingOver, NearlyUsed:
		return avg.Amount > why.Line.Base.Amount
	}
	return false
}

// around fills in what belongs to a budget besides its figures.
func (p picture) around(r kernel.Reader, b domain.Budget, out *Why) error {
	byID := make(map[string]domain.Category, len(p.figures.Categories))
	for _, c := range p.figures.Categories {
		byID[c.ID] = c
	}
	for _, id := range b.TrackedCategoryIDs() {
		if c, ok := byID[id]; ok {
			out.Counts = append(out.Counts, c.Name)
			out.CountIDs = append(out.CountIDs, c.ID)
			out.CountIcons = append(out.CountIcons, categoryIconOf(c, byID))
		}
	}
	for _, tag := range b.TrackedTags {
		out.Counts = append(out.Counts, tag)
		out.CountIDs = append(out.CountIDs, "")
		out.CountIcons = append(out.CountIcons, "")
	}
	goals, err := kernel.List(r, kernel.Goals)
	if err != nil {
		return err
	}
	for _, goal := range goals {
		linked := goal.ID == b.LinkedGoalID
		if linked || out.Goal == nil && !goal.Archived && slices.Contains(goal.BudgetIDs, b.ID) {
			out.Goal = &Choice{ID: goal.ID, Name: goal.Name}
		}
		if linked {
			break
		}
	}
	tasks, err := kernel.List(r, kernel.Tasks)
	for _, task := range tasks {
		if task.RelatedType == domain.RelatedBudget && task.RelatedID == b.ID && task.Status != domain.StatusDone {
			out.OpenTasks++
		}
	}
	return err
}

// categoryIconOf names the glyph of a category: its own, or the one of an ancestor above it.
func categoryIconOf(category domain.Category, byID map[string]domain.Category) string {
	var above []domain.Category
	for at := category; at.ParentID != "" && len(above) < len(byID); {
		parent, ok := byID[at.ParentID]
		if !ok {
			break
		}
		above, at = append(above, parent), parent
	}
	return caticon.ForChain(category, above)
}

// icons returns what names the glyph of a category by its id, empty for one that is not there.
func (p picture) icons() func(id string) string {
	byID := make(map[string]domain.Category, len(p.figures.Categories))
	for _, c := range p.figures.Categories {
		byID[c.ID] = c
	}
	return func(id string) string {
		if c, ok := byID[id]; ok {
			return categoryIconOf(c, byID)
		}
		return ""
	}
}

type shopMeta struct {
	allTransfer bool
	count       int
	txnID       string
}

func driverKey(t domain.Transaction, shopName func(string) string) string {
	raw := strings.TrimSpace(t.Payee)
	if raw == "" {
		raw = strings.TrimSpace(t.Desc)
	}
	if shopName != nil {
		if d := strings.TrimSpace(shopName(raw)); d != "" {
			return strings.ToLower(d)
		}
	}
	return strings.ToLower(raw)
}

func shopMetadata(counted []domain.Transaction, shopName func(string) string) map[string]*shopMeta {
	byKey := make(map[string]*shopMeta, len(counted))
	for _, t := range counted {
		key := driverKey(t, shopName)
		meta := byKey[key]
		if meta == nil {
			byKey[key] = &shopMeta{allTransfer: t.IsTransfer(), count: 1, txnID: t.ID}
			continue
		}
		meta.allTransfer = meta.allTransfer && t.IsTransfer()
		meta.count++
		meta.txnID = ""
	}
	return byKey
}

func (p picture) why(line Line, v budgeting.ViewBudget, shopName func(string) string) (Why, error) {
	out := Why{Line: line}
	if !v.Valid {
		return out, nil
	}
	covers := func(id string) bool { return v.Budget.TracksCategory(id) || v.Covers[id] }
	ledger, code := *p.figures.Ledger, v.Status.Spent.Currency
	activeStart, active := budgeting.ActiveRange(v.Budget, v.Start, v.End)
	until := budgeting.CountedUntil(v.Start, v.End, p.now)
	var drivers []budgeting.Driver
	var counted []domain.Transaction
	var err error
	if active && activeStart.Before(until) {
		drivers, err = budgeting.TopDrivers(v.Budget, ledger, activeStart, until, p.rates, covers, shopsShown, shopName)
		if err != nil {
			return Why{}, err
		}
		counted = slices.Clone(budgeting.Contributing(v.Budget, ledger, activeStart, until, covers))
	}
	slices.SortStableFunc(counted, func(a, b domain.Transaction) int { return b.Date.Compare(a.Date) })
	for _, t := range counted {
		out.TransactionIDs = append(out.TransactionIDs, t.ID)
	}
	out.HasTransactions = len(counted) > 0
	if !out.HasTransactions && active && activeStart.Before(until) {
		raw := budgeting.WithAccountOwners(budgeting.NewNettedLedger(p.figures.Transactions), p.figures.Accounts)
		out.HasTransactions = budgeting.ContributingCount(v.Budget, raw, activeStart, until, covers) > 0
	}
	out.Payments = len(counted)
	byShop := shopMetadata(counted, shopName)
	var most int64
	for i, d := range drivers {
		if i == 0 {
			most = d.Amount
		}
		shop := Shop{Name: d.Label, Amount: money.New(d.Amount, d.Currency), Last: d.Date}
		if meta := byShop[strings.ToLower(d.Label)]; meta != nil {
			shop.IsTransfer = meta.allTransfer
			shop.TransactionID = meta.txnID
		}
		out.Shops = append(out.Shops, shop)
	}
	var before int64
	if v.HasPrior {
		start, end := budgeting.RangeBefore(v.Budget, p.day, p.weekStart, p.payday)
		before = v.Prior.Spent.Amount // of the payments that are counted, to compare the average of one
		if prevStart, ok := budgeting.ActiveRange(v.Budget, start, end); ok {
			out.PreviousPayments = budgeting.ContributingCount(v.Budget, ledger, prevStart, end, covers)
		}
	}
	found, _ := budgetview.ExplainOver(v.Status, most, out.Payments, before, out.PreviousPayments)
	out.Reason = reasons[found.Reason]
	if out.Reason == BillsPaidByTransfer && line.SetAside.Amount > line.PaidByTransfer.Amount {
		out.Reason = SetAsideForLater
	}
	out.By = money.New(max(found.OverMinor, found.ProjectedOverMinor), code)
	out.Average, out.PreviousAverage = money.New(found.AvgMinor, code), money.New(found.PriorAvgMinor, code)
	for _, bill := range v.Committed.PaidByTransferItems {
		out.TransferBills = append(out.TransferBills, Bill{
			RecurringID: bill.RecurringID, Name: bill.Label, Amount: bill.Amount, Interest: bill.Interest, Due: bill.Due,
		})
	}
	for _, bill := range v.LandingItems {
		if bill.Freed {
			out.Freed = append(out.Freed, Bill{RecurringID: bill.RecurringID, Name: bill.Label, Amount: bill.Amount})
		}
	}
	slices.SortFunc(out.TransferBills, func(a, b Bill) int {
		return cmp.Or(cmp.Compare(b.Amount.Amount, a.Amount.Amount), cmp.Compare(a.Name, b.Name), cmp.Compare(a.RecurringID, b.RecurringID))
	})
	return out, nil
}

func (s service) Year(ctx context.Context, year int, memberID string) (Year, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Year, error) {
		if err := kernel.CheckDay("year", time.Date(min(max(year, 1), 9999), time.July, 1, 0, 0, 0, 0, time.UTC)); err != nil {
			return Year{}, err
		}
		in, err := s.view(r, time.Time{})
		if err != nil {
			return Year{}, err
		}
		figures, bills, err := in.figuresWithBills(r)
		if err != nil {
			return Year{}, err
		}
		all, err := kernelread.BudgetsWithRemoved(r)
		if err != nil {
			return Year{}, err
		}
		yearStart := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
		all = slices.DeleteFunc(all, func(b domain.Budget) bool {
			return !b.EndedOn.IsZero() && !dateutil.DayStart(b.EndedOn).After(yearStart)
		})
		debts, err := bills.Debts()
		if err != nil {
			return Year{}, err
		}
		book, err := saving.ReadFrom(r, in.moment, debts)
		if err != nil {
			return Year{}, err
		}
		if memberID, err = in.member(r, memberID); err != nil {
			return Year{}, err
		}
		var budgets []domain.Budget
		for _, b := range budgeting.ViewBudgets(all, memberID) {
			budgets = append(budgets, b.WithBaseCurrency(in.base))
		}
		return in.year(year, budgets, figures, book.Goals)
	})
}

func (c calendar) year(year int, budgets []domain.Budget, figures budgeting.ViewInput, goals []goalplan.Goal) (Year, error) {
	built := budgetview.BuildAnnual(budgets, *figures.Ledger, figures.Categories, year, c.rates, c.weekStart, c.now)
	if built.Err != nil {
		return Year{}, built.Err
	}
	grid := built.Grid
	// An archived debt is asked for nothing. What went to it before stays in the months that are over.
	bills, _ := split(figures.Recurring, func(bill domain.Recurring) bool { return !txnclassify.PaysArchived(bill, figures.Accounts) })
	ahead := budgetview.ProjectAnnual(grid, budgets, figures.Accounts, built.Covers, bills, goals, c.now, c.rates)
	unknown, err := c.addAlsoGone(&grid, budgets, built.Covers, figures)
	if err != nil {
		return Year{}, err
	}
	if len(unknown) > 0 {
		return c.yearWithout(unknown, year, budgets, figures, goals)
	}
	out := Year{Year: year, Base: c.base, Ahead: ahead.FromMonth, Planned: grid.GrandPlan, Spent: grid.GrandActual}
	if ahead.FromMonth < 12 {
		out.Missing = c.unratedAhead(budgets, built.Covers, figures.Accounts, bills, goals)
	}
	if ahead.Err != nil && !currency.NoRate(ahead.Err) {
		return Year{}, ahead.Err
	}
	month := func(cell budgeting.AnnualGridCell, expected int64) Month {
		by := money.Zero(c.base)
		if cell.Over {
			by = money.New(cell.Actual.Amount-cell.Plan.Amount, c.base) // No overflow: both are amounts of the same grid.
		}
		return Month{Planned: cell.Plan, Spent: cell.Actual, Expected: money.New(expected, c.base), Over: cell.Over, By: by}
	}
	first := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
	for i, row := range grid.Rows {
		line := YearLine{ID: row.BudgetID, Name: row.Name, Saving: row.Saving, Planned: row.PlanTotal, Spent: row.ActualTotal}
		if row.Error != nil {
			line = YearLine{ID: row.BudgetID, Name: row.Name, Saving: row.Saving}
			covers := budgeting.ViewBudget{Budget: budgets[i], Covers: built.Covers[row.BudgetID]}
			line.Missing = figures.UnratedBetween(covers, first, budgeting.CountedUntil(first, first.AddDate(1, 0, 0), c.now))
			out.LeftOut = append(out.LeftOut, row.Name)
			out.Budgets = append(out.Budgets, line)
			continue
		}
		for m, cell := range row.Cells {
			line.Months[m] = month(cell, ahead.PerBudget[row.BudgetID][m])
		}
		out.Budgets = append(out.Budgets, line)
	}
	for m := range out.Months {
		plan, actual := grid.MonthPlanTotals[m], grid.MonthActualTotals[m]
		out.Months[m] = month(budgeting.AnnualGridCell{Plan: plan, Actual: actual, Over: actual.Amount > plan.Amount}, ahead.Totals[m])
	}
	out.Rest = out.Planned
	for _, m := range out.Months {
		if out.Rest, err = out.Rest.Sub(m.Planned); err != nil {
			return Year{}, err
		}
	}
	if err := c.fillYearPoolCovered(&out, budgets); err != nil {
		return Year{}, err
	}
	return out, nil
}

// yearWithout is year with budgets that have no figures, by the currencies that they miss.
func (c calendar) yearWithout(unknown map[string][]string, year int, budgets []domain.Budget, figures budgeting.ViewInput, goals []goalplan.Goal) (Year, error) {
	_, known := split(budgets, func(b domain.Budget) bool { return unknown[b.ID] != nil })
	out, err := c.year(year, known, figures, goals)
	if err != nil {
		return Year{}, err
	}
	place := make(map[string]int, len(budgets))
	for i, b := range budgets {
		place[b.ID] = i
		if codes := unknown[b.ID]; codes != nil {
			out.LeftOut = append(out.LeftOut, b.Name)
			out.Budgets = append(out.Budgets, YearLine{ID: b.ID, Name: b.Name, Missing: c.missing(codes)})
		}
	}
	slices.SortStableFunc(out.Budgets, func(a, b YearLine) int { return cmp.Compare(place[a.ID], place[b.ID]) })
	return out, nil
}

// addAlsoGone counts as spent what else is gone of the budgets in the months up to today, once in the sums of all
// budgets, as a budget's own page does: see budgeting.AlsoGone. unknown are the budgets that have no figures
// because of a payment by transfer, with the currencies that they miss.
func (c calendar) addAlsoGone(grid *budgeting.AnnualGrid, budgets []domain.Budget, covers map[string]map[string]bool, figures budgeting.ViewInput) (unknown map[string][]string, err error) {
	bills, _ := budgeting.RatedRecurring(figures.Recurring, c.rates)
	known := figures.Known()
	var scopes []domain.Budget
	rows := make(map[string]*budgeting.AnnualGridRow)
	for i, b := range budgets {
		if b.IsSaving() || b.TrackingOnly || grid.Rows[i].Error != nil {
			continue
		}
		b.CategoryIDs = budgeting.ScopeOf(b, covers[b.ID]).CategoryIDs
		if slices.ContainsFunc(bills, func(bill domain.Recurring) bool { return budgeting.CountsBillEver(b, bill, figures.Accounts, nil) }) {
			scopes, rows[b.ID] = append(scopes, b), &grid.Rows[i]
		}
	}
	if len(scopes) == 0 {
		return nil, nil
	}
	unknown = map[string][]string{}
	months := c.byMonth(*figures.Ledger, grid.Year)
	union := budgeting.PrepareSpendUnionWithCovers(scopes, covers)
	add := func(to *money.Money, amount money.Money) (err error) {
		*to, err = to.Add(amount)
		return err
	}
	for m, booked := range months {
		start := time.Date(grid.Year, time.Month(m+1), 1, 0, 0, 0, 0, time.UTC)
		if start.After(c.now) {
			break
		}
		end := dateutil.AddMonths(start, 1)
		for _, b := range scopes {
			from, active := budgeting.ActiveRange(b, start, end)
			if !active {
				continue
			}
			also, err := budgeting.AlsoGone(b, bills, booked, known, from, end, c.now, c.base, c.rates)
			if codes := noRateIn(err); codes != nil {
				unknown[b.ID] = append(unknown[b.ID], codes...)
				continue
			}
			if err != nil {
				return nil, err
			}
			row := rows[b.ID]
			cell := &row.Cells[m]
			if err := errors.Join(add(&cell.Actual, also), add(&row.ActualTotal, also)); err != nil {
				return nil, err
			}
			cell.Over = cell.Actual.Amount > cell.Plan.Amount
		}
		_, counted := split(booked, func(t domain.Transaction) bool {
			_, counts, _ := union.Contribution(budgeting.WholeIn(t, c.rates, c.base))
			return !counts
		})
		all, err := budgeting.AlsoGoneTogether(scopes, bills, budgeting.WithWorth(booked, c.base, c.rates), counted, known, start, end, c.now, c.base, c.rates)
		if err != nil {
			return nil, err
		}
		if err := errors.Join(add(&grid.MonthActualTotals[m], all), add(&grid.GrandActual, all)); err != nil {
			return nil, err
		}
	}
	return unknown, nil
}

// byMonth sorts the transactions of a year up to today into its months.
func (c calendar) byMonth(all []domain.Transaction, year int) (out [12][]domain.Transaction) {
	tomorrow := dateutil.DayStart(c.now).AddDate(0, 0, 1)
	for i := range all {
		t := &all[i]
		if t.Date.Year() == year && t.Date.Before(tomorrow) {
			out[t.Date.Month()-1] = append(out[t.Date.Month()-1], *t)
		}
	}
	return out
}

// unratedAhead lists the currencies without a rate among the bills and goals still to be paid that budgets count.
func (c calendar) unratedAhead(budgets []domain.Budget, covers map[string]map[string]bool, accounts []domain.Account, bills []domain.Recurring, goals []goalplan.Goal) []string {
	var codes []string
	for _, bill := range bills {
		if bill.Active() && !bill.NextDue.IsZero() && slices.ContainsFunc(budgets, func(b domain.Budget) bool { return budgeting.CountsBill(b, bill, accounts, covers[b.ID]) }) {
			codes = append(codes, bill.Amount.Currency)
		}
	}
	for _, goal := range goals {
		if !goal.Archived && slices.ContainsFunc(budgets, func(b domain.Budget) bool {
			return slices.Contains(goal.BudgetIDs, b.ID) || covers[b.ID][goal.CategoryID] && budgeting.OwnsGoal(b, goal.Goal)
		}) {
			codes = append(codes, goal.Missing...)
		}
	}
	return c.missing(codes)
}
