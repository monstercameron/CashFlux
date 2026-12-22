// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/budgetview"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payeealias"
	"github.com/monstercameron/CashFlux/internal/whyover"
)

// shopsShown is how many shops Why lists.
const shopsShown = 5

var reasons = map[whyover.Reason]Reason{
	whyover.ReasonOneCharge: OneShop, whyover.ReasonMoreOften: MoreOften, whyover.ReasonPricier: Pricier,
	whyover.ReasonEarlyPace: TooFast, whyover.ReasonSteady: NoSingleCause,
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
		// The page's own picture of the budget, so that the two never disagree.
		p, err := s.picture(r, View{From: in.day, To: in.day.AddDate(0, 0, 1)})
		if err != nil {
			return Why{}, err
		}
		aliases, err := kernel.List(r, kernel.PayeeAliases)
		if err != nil {
			return Why{}, err
		}
		p.views = nil
		return p.why(budgeting.EvaluateViewBudget(b, p.figures), payeealias.NewResolver(aliases).Resolve)
	})
}

func (p picture) why(v budgeting.ViewBudget, shopName func(string) string) (Why, error) {
	out := Why{Line: p.line(v)}
	if !v.Valid {
		return out, nil
	}
	covers := func(id string) bool { return v.Budget.TracksCategory(id) || v.Covers[id] }
	ledger, code := *p.figures.Ledger, v.Status.Spent.Currency
	until := budgeting.UnbudgetedCutoffEnd(v.Start, v.End, p.now)
	drivers, err := budgeting.TopDrivers(v.Budget, ledger, v.Start, until, p.rates, covers, shopsShown, shopName)
	if err != nil {
		return Why{}, err
	}
	var most int64
	for i, d := range drivers {
		if i == 0 {
			most = d.Amount
		}
		out.Shops = append(out.Shops, Shop{Name: d.Label, Amount: money.New(d.Amount, d.Currency), Last: d.Date})
	}
	counted := slices.Clone(budgeting.Contributing(v.Budget, ledger, v.Start, until, covers))
	slices.SortStableFunc(counted, func(a, b domain.Transaction) int { return b.Date.Compare(a.Date) })
	for _, t := range counted {
		out.Transactions = append(out.Transactions, t.ID)
	}
	out.Payments = len(counted)
	var before int64
	if v.HasPrior {
		start, end := budgeting.PreviousPeriodRangeAnchored(v.Budget.Period, p.day, p.weekStart, p.payday)
		before = v.Prior.Spent.Amount
		out.PreviousPayments = budgeting.ContributingCount(v.Budget, ledger, start, end, covers)
	}
	found, _ := budgetview.ExplainOver(v.Status, most, out.Payments, before, out.PreviousPayments)
	out.Reason = reasons[found.Reason]
	out.By = money.New(max(found.OverMinor, found.ProjectedOverMinor), code)
	out.Average, out.PreviousAverage = money.New(found.AvgMinor, code), money.New(found.PriorAvgMinor, code)
	return out, nil
}

func (s service) Year(ctx context.Context, year int, member string) (Year, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Year, error) {
		in, err := s.view(r, time.Time{})
		if err != nil {
			return Year{}, err
		}
		figures, err := in.figures(r)
		if err != nil {
			return Year{}, err
		}
		all, err := kernel.List(r, kernel.Budgets)
		if err != nil {
			return Year{}, err
		}
		goals, err := kernel.List(r, kernel.Goals)
		if err != nil {
			return Year{}, err
		}
		var budgets []domain.Budget
		for _, b := range budgeting.ViewBudgets(all, member) {
			budgets = append(budgets, b.WithBaseCurrency(in.base))
		}
		return in.year(year, budgets, figures, goals)
	})
}

func (c calendar) year(year int, budgets []domain.Budget, figures budgeting.ViewInput, goals []domain.Goal) (Year, error) {
	built := budgetview.BuildAnnual(budgets, *figures.Ledger, figures.Categories, year, c.rates, c.weekStart, c.now)
	if built.Err != nil {
		return Year{}, built.Err
	}
	grid := built.Grid
	ahead := budgetview.ProjectAnnual(grid, built.Covers, figures.Recurring, goals, c.now, c.rates)
	out := Year{Year: year, Base: c.base, Ahead: ahead.FromMonth, Planned: grid.GrandPlan, Spent: grid.GrandActual}
	if ahead.FromMonth < 12 {
		out.Missing = c.unratedAhead(figures.Recurring, goals)
	}
	if ahead.Err != nil && !errors.Is(ahead.Err, currency.ErrUnknownRate) && !errors.Is(ahead.Err, currency.ErrInvalidRate) {
		return Year{}, ahead.Err
	}
	month := func(cell budgeting.AnnualGridCell, expected int64) Month {
		return Month{Planned: cell.Plan, Spent: cell.Actual, Expected: money.New(expected, c.base), Over: cell.Over}
	}
	for i, row := range grid.Rows {
		line := YearLine{ID: row.BudgetID, Name: row.Name, Saving: row.Saving, Planned: row.PlanTotal, Spent: row.ActualTotal}
		if row.Error != nil {
			line = YearLine{ID: row.BudgetID, Name: row.Name, Saving: row.Saving}
			covers := budgeting.ViewBudget{Budget: budgets[i], Covers: built.Covers[row.BudgetID]}
			line.Missing = picture{calendar: c, figures: figures}.unratedIn(covers)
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
	return out, nil
}

// unratedAhead lists the currencies without a rate among bills and goals still to be paid.
func (c calendar) unratedAhead(bills []domain.Recurring, goals []domain.Goal) []string {
	var codes []string
	for _, bill := range bills {
		if bill.Active() && bill.Amount.IsNegative() && !bill.NextDue.IsZero() {
			codes = append(codes, bill.Amount.Currency)
		}
	}
	for _, goal := range goals {
		if !goal.Archived && goal.IsFinancial() {
			codes = append(codes, goal.TargetAmount.Currency)
		}
	}
	return c.missing(codes)
}
