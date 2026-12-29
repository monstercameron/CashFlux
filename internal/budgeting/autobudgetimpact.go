// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// AutoBudgetImpact is what an Auto-budget run would do to the household's plan
// as a whole (C593).
//
// The review list showed a per-category suggestion, a slider, and a total of the
// ticked rows. None of that answers the question the screen exists to answer —
// can I afford this? — because the total is of the CHANGES, not of the plan they
// land in: a suggestion that replaces an existing budget changes the household's
// total by the difference, not by its own size. That arithmetic belongs here,
// where it can be tested, rather than in a modal.
//
// Only household spending budgets take part. Saving-direction budgets are shown
// separately from the spending plan, and individual plans are outside the page's
// household allocation lens.
type AutoBudgetImpact struct {
	// BudgetedBefore / BudgetedAfter are the household's total monthly budgeted
	// amount, in minor units of the base currency, without and with the run.
	BudgetedBefore int64
	BudgetedAfter  int64
	// Income is the monthly income the plan is measured against; 0 when no basis
	// is known, in which case the Left figures are not meaningful.
	Income int64
}

// Change is the household's total change in monthly budgeted amount.
func (i AutoBudgetImpact) Change() int64 {
	change, _ := i.ChangeChecked()
	return change
}

func (i AutoBudgetImpact) LeftAfter() int64 {
	left, _ := i.LeftAfterChecked()
	return left
}

// ChangeChecked returns the monthly budget change or an overflow error.
func (i AutoBudgetImpact) ChangeChecked() (int64, error) {
	change, err := money.Sub(i.BudgetedAfter, i.BudgetedBefore)
	if err != nil {
		return 0, fmt.Errorf("calculate auto-budget change: %w", err)
	}
	return change, nil
}

// LeftBeforeChecked returns income less the current plan or an overflow error.
func (i AutoBudgetImpact) LeftBeforeChecked() (int64, error) {
	left, err := money.Sub(i.Income, i.BudgetedBefore)
	if err != nil {
		return 0, fmt.Errorf("calculate amount left before auto-budget: %w", err)
	}
	return left, nil
}

// LeftAfterChecked returns income less the proposed plan or an overflow error.
func (i AutoBudgetImpact) LeftAfterChecked() (int64, error) {
	left, err := money.Sub(i.Income, i.BudgetedAfter)
	if err != nil {
		return 0, fmt.Errorf("calculate amount left after auto-budget: %w", err)
	}
	return left, nil
}

// HasIncome reports whether an income basis is known, so the UI can show the
// left-over figures rather than implying zero income.
func (i AutoBudgetImpact) HasIncome() bool { return i.Income > 0 }

// AutoBudgetImpactOfChecked computes a plan impact and reports sum overflow.
func AutoBudgetImpactOfChecked(budgets []domain.Budget, income int64, limits map[string]int64) (AutoBudgetImpact, error) {
	out := AutoBudgetImpact{Income: income}
	var err error
	replaced := map[string]bool{}
	for _, b := range budgets {
		if b.Period != domain.PeriodMonthly || !autoBudgetImpactEligible(b) {
			continue
		}
		out.BudgetedBefore, err = money.Add(out.BudgetedBefore, b.Limit.Amount)
		if err != nil {
			return AutoBudgetImpact{}, fmt.Errorf("sum current auto-budget plan: %w", err)
		}
		if next, ok := limits[b.CategoryID]; ok && !replaced[b.CategoryID] {
			replaced[b.CategoryID] = true
			out.BudgetedAfter, err = money.Add(out.BudgetedAfter, next)
			if err != nil {
				return AutoBudgetImpact{}, fmt.Errorf("sum proposed auto-budget plan: %w", err)
			}
			continue
		}
		out.BudgetedAfter, err = money.Add(out.BudgetedAfter, b.Limit.Amount)
		if err != nil {
			return AutoBudgetImpact{}, fmt.Errorf("sum proposed auto-budget plan: %w", err)
		}
	}
	for cat, amt := range limits {
		if !replaced[cat] {
			out.BudgetedAfter, err = money.Add(out.BudgetedAfter, amt)
			if err != nil {
				return AutoBudgetImpact{}, fmt.Errorf("sum proposed auto-budget plan: %w", err)
			}
		}
	}
	return out, nil
}

func trackedBudgetCategories(budgets []domain.Budget) map[string]bool {
	tracked := make(map[string]bool)
	for _, budget := range budgets {
		for _, categoryID := range budget.TrackedCategoryIDs() {
			tracked[categoryID] = true
		}
	}
	return tracked
}

func autoBudgetImpactEligible(b domain.Budget) bool {
	return !b.Direction.IsSaving() && b.Scope != domain.ScopeIndividual && (b.OwnerID == "" || b.OwnerID == domain.GroupOwnerID)
}

func householdSpendBudgets(budgets []domain.Budget) []domain.Budget {
	out := make([]domain.Budget, 0, len(budgets))
	for _, b := range budgets {
		if autoBudgetImpactEligible(b) {
			out = append(out, b)
		}
	}
	return out
}
