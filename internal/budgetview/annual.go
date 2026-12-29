// SPDX-License-Identifier: MIT
package budgetview

import (
	"cmp"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/budgetplan"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/money"
	"slices"
	"time"
)

// ScenarioStepMinor is one income step in base currency minor units.
const ScenarioStepMinor int64 = 10000

// AnnualBuild includes the checked grid and its budget category cover sets.
type AnnualBuild struct {
	Grid   budgeting.AnnualGrid
	Covers map[string]map[string]bool
	Err    error
}

// BuildAnnual delegates domain arithmetic and computes category coverage once.
func BuildAnnual(budgets []domain.Budget, ledger budgeting.NettedLedger, cats []domain.Category, year int, rates currency.Rates, week time.Weekday, now time.Time) AnnualBuild {
	covers := make(map[string]map[string]bool, len(budgets))
	for _, b := range budgets {
		covers[b.ID] = categorytree.DescendantsOfAll(cats, b.TrackedCategoryIDs())
	}
	grid, err := budgeting.BuildAnnualGrid(budgets, ledger, year, rates, week, now, covers)
	return AnnualBuild{Grid: grid, Covers: covers, Err: err}
}

// CurrentMonth returns the zero-based current column, or -1 for another year.
func CurrentMonth(now time.Time, year int) int {
	if now.Year() == year {
		return int(now.Month()) - 1
	}
	return -1
}

// FutureMonth is the first projected column (12 means there are none).
func FutureMonth(grid budgeting.AnnualGrid, now time.Time) int {
	if grid.CurrentMonth >= 0 {
		return grid.CurrentMonth + 1
	}
	if grid.Year > now.Year() {
		return 0
	}
	return 12
}

// AnnualProjection holds the future-month amounts after coverage deduplication.
type AnnualProjection struct {
	FromMonth int
	PerBudget map[string]budgetplan.MonthAmounts
	Totals    budgetplan.MonthAmounts
	Err       error
}

// ProjectAnnual maps recurring bills and goals onto rows and unique column totals. budgets are those of the grid. A
// budget of one person counts only bills and goals that are theirs, see budgeting.CountsBill, and the totals count
// what at least one of the budgets counts.
func ProjectAnnual(grid budgeting.AnnualGrid, budgets []domain.Budget, accounts []domain.Account, covers map[string]map[string]bool, recurrings []domain.Recurring, goals []goalplan.Goal, now time.Time, rates currency.Rates) AnnualProjection {
	out := AnnualProjection{FromMonth: FutureMonth(grid, now)}
	out.PerBudget = make(map[string]budgetplan.MonthAmounts, len(budgets))
	project := func(count budgetplan.Counting) budgetplan.Projection {
		return budgetplan.Project(recurrings, goals, count, grid.Year, out.FromMonth, grid.Currency, rates, now)
	}
	summed := map[string]bool{}
	for _, r := range grid.Rows {
		summed[r.BudgetID] = !r.Saving && r.Error == nil
	}
	var spending []domain.Budget
	var ids []string
	byPerson := map[string]budgetplan.Projection{} // the empty one is that of all shared budgets
	for _, b := range budgets {
		whose := ""
		if b.Scope == domain.ScopeIndividual {
			whose = "of " + b.OwnerID
		}
		projection, known := byPerson[whose]
		if !known {
			projection = project(budgetplan.Counting{
				Bill: func(bill domain.Recurring) bool { return budgeting.OwnsBill(b, bill, accounts) },
				Goal: func(goal domain.Goal) bool { return budgeting.OwnsGoal(b, goal) },
			})
			byPerson[whose] = projection
		}
		// What is not known is in neither, so the sum is that of the rows also then.
		row, err := projection.PerBudget([]string{b.ID}, covers)
		if out.Err = cmp.Or(out.Err, err); row == nil {
			return AnnualProjection{FromMonth: out.FromMonth, Err: err}
		}
		out.PerBudget[b.ID] = row[b.ID]
		if summed[b.ID] {
			spending, ids = append(spending, b), append(ids, b.ID)
		}
	}
	together := budgetplan.Counting{
		Bill: func(bill domain.Recurring) bool {
			return slices.ContainsFunc(spending, func(b domain.Budget) bool { return budgeting.CountsBill(b, bill, accounts, covers[b.ID]) })
		},
		Goal: func(goal domain.Goal) bool {
			return slices.ContainsFunc(spending, func(b domain.Budget) bool { return covers[b.ID][goal.CategoryID] && budgeting.OwnsGoal(b, goal) })
		},
	}
	totals, err := project(together).TotalUnique(ids, covers)
	out.Totals, out.Err = totals, cmp.Or(out.Err, err)
	return out
}

// GridColClass returns the historical column tone modifiers.
func GridColClass(i, current, fromMonth int) string {
	switch {
	case i == 12:
		return " is-total"
	case i == current:
		return " is-current"
	case i >= fromMonth:
		return " is-future"
	default:
		return ""
	}
}

// MonthFullKeys are the existing full-month catalog keys, in calendar order.
var MonthFullKeys = [12]string{
	"budgets.month.january", "budgets.month.february", "budgets.month.march", "budgets.month.april",
	"budgets.month.mayFull", "budgets.month.june", "budgets.month.july", "budgets.month.august",
	"budgets.month.september", "budgets.month.october", "budgets.month.november", "budgets.month.december",
}

func spendingBudgetsOnly(budgets []domain.Budget) []domain.Budget {
	out := make([]domain.Budget, 0, len(budgets))
	for _, b := range budgets {
		if !b.IsSaving() {
			out = append(out, b)
		}
	}
	return out
}

// AnnualCellPresentation is the complete non-rendering decision for a grid cell.
type AnnualCellPresentation struct{ Class, PrimaryClass, Primary, Title, Aria string }

// AnnualSummary carries the top-line KPIs for the Plan the year panel.
type AnnualSummary struct {
	PlanTotal      money.Money
	ActualTotal    money.Money
	RemainingTotal money.Money
	UsedPct        int
	OverCellCount  int
	OverMonthCount int
	OverRowCount   int
	RowCount       int
	OverPlan       bool
}

// SummarizeAnnual derives the annual plan, year-to-date actual, remaining room,
// and past/current over-budget month count from a built AnnualGrid. Future
// months (m >= fromMonth) are never counted as overspent actuals.
func SummarizeAnnual(grid budgeting.AnnualGrid, fromMonth int) AnnualSummary {
	out := AnnualSummary{
		PlanTotal:   grid.GrandPlan,
		ActualTotal: grid.GrandActual,
	}
	diff, err := money.Sub(grid.GrandPlan.Amount, grid.GrandActual.Amount)
	if err == nil {
		out.RemainingTotal = money.New(diff, grid.Currency)
	} else {
		out.RemainingTotal = money.New(0, grid.Currency)
	}
	out.OverPlan = grid.GrandActual.Amount > grid.GrandPlan.Amount
	if grid.GrandPlan.Amount > 0 && grid.GrandActual.Amount > 0 {
		out.UsedPct = int((grid.GrandActual.Amount*100 + grid.GrandPlan.Amount/2) / grid.GrandPlan.Amount)
	}
	var overMonths [12]bool
	for _, r := range grid.Rows {
		if r.Error != nil || r.Saving {
			continue
		}
		out.RowCount++
		rowOver := false
		for m := 0; m < 12; m++ {
			if m >= fromMonth {
				continue
			}
			if r.Cells[m].Over {
				out.OverCellCount++
				overMonths[m] = true
				rowOver = true
			}
		}
		if rowOver {
			out.OverRowCount++
		}
	}
	for _, hit := range overMonths {
		if hit {
			out.OverMonthCount++
		}
	}
	return out
}
