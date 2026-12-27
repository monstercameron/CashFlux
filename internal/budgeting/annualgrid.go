// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// AnnualGridCell is one budget's plan vs actual for one calendar month (BG9).
type AnnualGridCell struct {
	// Plan is the budget's monthly-equivalent limit for the month (major-unit money
	// in the budget's limit currency).
	Plan money.Money
	// Actual is spend against the budget over that calendar month (rollup-aware).
	Actual money.Money
	// Over reports whether Actual exceeded Plan for the month — the toned cell.
	Over bool
}

// AnnualGridRow is one budget's twelve-month plan-vs-actual strip plus its totals.
type AnnualGridRow struct {
	BudgetID    string
	Name        string
	Cells       [12]AnnualGridCell // index 0 = January … 11 = December
	PlanTotal   money.Money        // Σ of the row's monthly plans
	ActualTotal money.Money        // Σ of the row's monthly actuals
	// Error explains why this row is incomplete. Other budgets remain usable.
	Error  error
	Saving bool
}

// AnnualGrid is the categories×months plan-vs-actual matrix for a year (BG9): a
// pure projection of the per-month budget evaluations the engine already computes.
// It is view-only — a reviewable year narrative with row and column totals, a
// highlighted current month, and over-toned cells.
type AnnualGrid struct {
	Year              int
	Currency          string
	Rows              []AnnualGridRow
	MonthPlanTotals   [12]money.Money // column plan totals across all budgets
	MonthActualTotals [12]money.Money // column actual totals across all budgets
	GrandPlan         money.Money
	GrandActual       money.Money
	// CurrentMonth is the 0-based month index (0 = January) to highlight when the
	// grid's year is the current year, else -1 (no highlight for a past/future year).
	CurrentMonth int
}

// BuildAnnualGrid projects every budget's plan vs actual across the twelve
// calendar months of year (BG9). Actual spend per cell is the rollup-aware
// EvaluateRollup spend over that calendar month; covers[budgetID] supplies the
// sub-category rollup set for a budget (nil → the budget's own categories). The
// plan per cell is the budget's monthly-equivalent limit. Row, column, and grand
// totals are accumulated in the shared grid currency (the rate table's base).
func BuildAnnualGrid(budgets []domain.Budget, all NettedLedger, year int, rates currency.Rates, weekStart time.Weekday, now time.Time, covers map[string]map[string]bool) (AnnualGrid, error) {
	cur := rates.Base
	if cur == "" {
		cur = "USD"
	}
	grid := AnnualGrid{Year: year, Currency: cur, CurrentMonth: -1}
	if now.Year() == year {
		grid.CurrentMonth = int(now.Month()) - 1
	}
	for i := 0; i < 12; i++ {
		grid.MonthPlanTotals[i] = money.Zero(cur)
		grid.MonthActualTotals[i] = money.Zero(cur)
	}
	grid.GrandPlan = money.Zero(cur)
	grid.GrandActual = money.Zero(cur)

	months := byMonth(all, year)
	for _, b := range budgets {
		row := buildAnnualRow(b, months, year, cur, rates, covers[b.ID])
		if row.Error == nil && !b.IsSaving() {
			var err error
			if grid.GrandPlan, err = grid.GrandPlan.Add(row.PlanTotal); err != nil {
				return AnnualGrid{}, err
			}
			for m := range row.Cells {
				if grid.MonthPlanTotals[m], err = grid.MonthPlanTotals[m].Add(row.Cells[m].Plan); err != nil {
					return AnnualGrid{}, err
				}
			}
		}
		grid.Rows = append(grid.Rows, row)
	}
	// Compute household monthly and annual actual totals using the union of
	// evaluable spending budgets so overlapping category/tag or parent/child
	// budgets never double-count a single purchase (#147).
	if err := addAnnualActuals(&grid, budgets, months, cur, rates, covers); err != nil {
		return AnnualGrid{}, err
	}
	return grid, nil
}

// byMonth buckets transactions into the twelve UTC calendar months of year, preserving order.
func byMonth(all NettedLedger, year int) (out [12]NettedLedger) {
	for i := range all {
		utc := all[i].Date.UTC()
		if utc.Year() != year {
			continue
		}
		out[int(utc.Month())-1] = append(out[int(utc.Month())-1], all[i])
	}
	return out
}

func annualMonthPlan(b domain.Budget, m int, start, end, activeStart time.Time, cur string, rates currency.Rates) (money.Money, error) {
	if b.TrackingOnly {
		return money.Zero(cur), nil
	}
	baseLimit, err := BudgetBaseAt(b, activeStart)
	if err != nil {
		return money.Money{}, fmt.Errorf("budget %q limit for %s: %w", b.ID, start.Format("2006-01"), err)
	}
	if baseLimit.Currency == "" {
		baseLimit.Currency = cur
	}
	yearly, err := PeriodEquivalent(baseLimit, b.Period, domain.PeriodYearly)
	if err != nil {
		return money.Money{}, fmt.Errorf("budget %q yearly plan: %w", b.ID, err)
	}
	// Cumulative integer rounding ensures the 12 monthly cells telescope
	// to the exact yearly normalized total with zero penny drift (#44).
	prevCum, err := money.MulDiv(yearly.Amount, int64(m), 12, money.RoundHalfAwayFromZero)
	if err != nil {
		return money.Money{}, fmt.Errorf("budget %q monthly plan: %w", b.ID, err)
	}
	currCum, err := money.MulDiv(yearly.Amount, int64(m+1), 12, money.RoundHalfAwayFromZero)
	if err != nil {
		return money.Money{}, fmt.Errorf("budget %q monthly plan: %w", b.ID, err)
	}
	planAmt := currCum - prevCum
	if activeStart.After(start) {
		monthDays := int64(dateutil.DaysBetween(start, end))
		activeDays := int64(dateutil.DaysBetween(activeStart, end))
		planAmt, err = money.MulDiv(planAmt, activeDays, monthDays, money.RoundHalfAwayFromZero)
		if err != nil {
			return money.Money{}, fmt.Errorf("budget %q partial-month plan: %w", b.ID, err)
		}
	}
	planBase, err := rates.Convert(money.New(planAmt, yearly.Currency), cur)
	if err != nil {
		return money.Money{}, fmt.Errorf("budget %q plan currency: %w", b.ID, err)
	}
	return planBase, nil
}

func buildAnnualRow(b domain.Budget, months [12]NettedLedger, year int, cur string, rates currency.Rates, cov map[string]bool) AnnualGridRow {
	row := AnnualGridRow{BudgetID: b.ID, Name: b.Name, Saving: b.IsSaving(), PlanTotal: money.Zero(cur), ActualTotal: money.Zero(cur)}
	var effDay time.Time
	if !b.EffectiveFrom.IsZero() {
		effDay = dateutil.CalendarDayUTC(b.EffectiveFrom)
	}
	for m := 0; m < 12; m++ {
		start := time.Date(year, time.Month(m+1), 1, 0, 0, 0, 0, time.UTC)
		end := time.Date(year, time.Month(m+2), 1, 0, 0, 0, 0, time.UTC)
		if !effDay.IsZero() && !effDay.Before(end) {
			row.Cells[m] = AnnualGridCell{Plan: money.Zero(cur), Actual: money.Zero(cur)}
			continue
		}
		activeStart := start
		if !effDay.IsZero() && effDay.After(start) {
			activeStart = effDay
		}
		planBase, err := annualMonthPlan(b, m, start, end, activeStart, cur, rates)
		if err != nil {
			row.Error = err
			break
		}
		st, err := EvaluateRollup(b, months[m], activeStart, end, rates, DefaultNearThreshold, cov)
		if err != nil {
			row.Error = fmt.Errorf("budget %q actual for %s: %w", b.ID, start.Format("2006-01"), err)
			break
		}
		actualBase, err := rates.Convert(st.Spent, cur)
		if err != nil {
			row.Error = fmt.Errorf("budget %q actual currency: %w", b.ID, err)
			break
		}
		row.Cells[m] = AnnualGridCell{
			Plan:   planBase,
			Actual: actualBase,
			Over:   !b.IsSaving() && !b.TrackingOnly && actualBase.Amount > planBase.Amount,
		}
		if row.PlanTotal, err = row.PlanTotal.Add(planBase); err != nil {
			row.Error = fmt.Errorf("budget %q plan total: %w", b.ID, err)
			break
		}
		if row.ActualTotal, err = row.ActualTotal.Add(actualBase); err != nil {
			row.Error = fmt.Errorf("budget %q actual total: %w", b.ID, err)
			break
		}
	}
	return row
}

func addAnnualActuals(grid *AnnualGrid, budgets []domain.Budget, months [12]NettedLedger, cur string, rates currency.Rates, covers map[string]map[string]bool) error {
	spendBudgets := make([]domain.Budget, 0, len(budgets))
	hasEff := false
	for i, b := range budgets {
		if !b.IsSaving() && i < len(grid.Rows) && grid.Rows[i].Error == nil {
			spendBudgets = append(spendBudgets, b)
			if !b.EffectiveFrom.IsZero() {
				hasEff = true
			}
		}
	}
	union := PrepareSpendUnionWithCovers(spendBudgets, covers)
	for m := 0; m < 12; m++ {
		monthActual := money.Zero(cur)
		start := time.Date(grid.Year, time.Month(m+1), 1, 0, 0, 0, 0, time.UTC)
		end := time.Date(grid.Year, time.Month(m+2), 1, 0, 0, 0, 0, time.UTC)
		monthUnion := union
		midMonth := false
		if hasEff {
			active := make([]domain.Budget, 0, len(spendBudgets))
			for _, b := range spendBudgets {
				if b.EffectiveFrom.IsZero() {
					active = append(active, b)
					continue
				}
				eff := dateutil.CalendarDayUTC(b.EffectiveFrom)
				if eff.Before(end) {
					active = append(active, b)
					if eff.After(start) {
						midMonth = true
					}
				}
			}
			monthUnion = PrepareSpendUnionWithCovers(active, covers)
		}
		for i := range months[m] {
			activeUnion := monthUnion
			if midMonth {
				txDay := months[m][i].Date.UTC()
				active := make([]domain.Budget, 0, len(spendBudgets))
				for _, b := range spendBudgets {
					if b.EffectiveFrom.IsZero() || !txDay.Before(dateutil.CalendarDayUTC(b.EffectiveFrom)) {
						active = append(active, b)
					}
				}
				activeUnion = PrepareSpendUnionWithCovers(active, covers)
			}
			contrib, matched, _ := activeUnion.Contribution(WholeIn(months[m][i], rates, cur))
			if !matched {
				continue
			}
			conv, err := rates.Convert(contrib, cur)
			if err != nil {
				return err
			}
			monthActual, err = monthActual.Add(conv)
			if err != nil {
				return err
			}
		}
		grid.MonthActualTotals[m] = monthActual
		var err error
		if grid.GrandActual, err = grid.GrandActual.Add(monthActual); err != nil {
			return err
		}
	}
	return nil
}
