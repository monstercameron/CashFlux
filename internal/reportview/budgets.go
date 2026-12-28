// SPDX-License-Identifier: MIT

package reportview

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/spendmix"
)

// AdherenceState describes the report's published ten-percent tolerance above
// a spending cap. It is independent of the live budget page's pace warnings.
type AdherenceState string

const (
	// AdherenceQuiet means no spending was recorded.
	AdherenceQuiet AdherenceState = "quiet"
	// AdherenceWithin means spending did not exceed the cap.
	AdherenceWithin AdherenceState = "within"
	// AdherenceNear means spending exceeded the cap by at most ten percent.
	AdherenceNear AdherenceState = "near"
	// AdherenceOver means spending exceeded the cap by more than ten percent.
	AdherenceOver AdherenceState = "over"
)

// BudgetMonth holds one monthly adherence cell in base-currency minor units.
type BudgetMonth struct {
	Start time.Time
	Spent int64
	State AdherenceState
}

// BudgetAdherenceRow contains either monthly cells or a full-year comparison
// for a nonmonthly budget. Every monetary figure uses the display base currency.
type BudgetAdherenceRow struct {
	Budget                               domain.Budget
	Limit                                int64
	Months                               []BudgetMonth
	MonthsOver                           int
	AnnualLimit, AnnualSpent, AnnualOver int64
	AnnualPercent                        int64
	AnnualState                          AdherenceState
}

// BudgetAdherence is the report's complete evaluable budget rows and verdict
// counts. Failed rows never increase Clean or Counted.
type BudgetAdherence struct {
	Rows           []BudgetAdherenceRow
	Clean, Counted int
}

// BuildBudgetAdherence evaluates the report's monthly strips and explicitly
// annualized nonmonthly caps. all must be the household refund-netted ledger:
// these rows are labelled household-wide even when report activity is scoped.
// The existing review displays at most twelve monthly cells. An evaluation
// failure excludes the whole row and is returned alongside usable rows.
func BuildBudgetAdherence(budgets []domain.Budget, all budgeting.NettedLedger, bounds []time.Time, rates currency.Rates) (BudgetAdherence, error) {
	var out BudgetAdherence
	if len(bounds) < 2 {
		return out, nil
	}
	var failures []error
	for _, b := range budgets {
		row, err := buildBudgetAdherenceRow(b, all, bounds, rates)
		if err != nil {
			failures = append(failures, fmt.Errorf("report budget %q: %w", b.ID, err))
			continue
		}
		if row.Limit <= 0 || (len(row.Months) == 0 && row.AnnualLimit <= 0) {
			continue
		}
		out.Rows = append(out.Rows, row)
		out.Counted++
		if len(row.Months) > 0 && row.MonthsOver == 0 || len(row.Months) == 0 && row.AnnualSpent <= row.AnnualLimit {
			out.Clean++
		}
	}
	return out, errors.Join(failures...)
}

func buildBudgetAdherenceRow(b domain.Budget, all budgeting.NettedLedger, bounds []time.Time, rates currency.Rates) (BudgetAdherenceRow, error) {
	limit := b.Limit
	if limit.Currency == "" {
		limit = money.New(limit.Amount, rates.Base)
	}
	baseLimit, err := rates.Convert(limit, rates.Base)
	if err != nil {
		return BudgetAdherenceRow{}, err
	}
	row := BudgetAdherenceRow{Budget: b, Limit: baseLimit.Amount}
	if row.Limit <= 0 {
		return row, nil
	}
	spentBase := func(start, end time.Time) (int64, error) {
		activeStart, active := budgeting.ActiveRange(b, start, end)
		if !active {
			return 0, nil
		}
		spent, err := budgeting.Spent(b, all, activeStart, end, rates)
		if err != nil {
			return 0, err
		}
		converted, err := rates.Convert(spent, rates.Base)
		return converted.Amount, err
	}
	if b.Period == domain.PeriodMonthly || b.Period == "" {
		bWithBase := b.WithBaseCurrency(rates.Base)
		for i := 0; i+1 < len(bounds) && i < 12; i++ {
			win, err := budgeting.ActivePeriod(bWithBase, bounds[i], bounds[i+1])
			if err != nil {
				return BudgetAdherenceRow{}, err
			}
			if !win.Active {
				row.Months = append(row.Months, BudgetMonth{Start: bounds[i], Spent: 0, State: AdherenceQuiet})
				continue
			}
			cellLimit, err := rates.Convert(win.Base, rates.Base)
			if err != nil {
				return BudgetAdherenceRow{}, err
			}
			spent, err := spentBase(win.ActiveStart, bounds[i+1])
			if err != nil {
				return BudgetAdherenceRow{}, err
			}
			state := adherenceState(spent, cellLimit.Amount)
			row.Months = append(row.Months, BudgetMonth{Start: bounds[i], Spent: spent, State: state})
			if state == AdherenceOver {
				row.MonthsOver++
			}
		}
		return row, nil
	}
	planned, err := budgetPlanForWindow(b, bounds[0], bounds[len(bounds)-1], rates)
	if err != nil {
		return BudgetAdherenceRow{}, err
	}
	row.AnnualLimit = planned.Amount
	if row.AnnualLimit <= 0 {
		return row, nil
	}
	row.AnnualSpent, err = spentBase(bounds[0], bounds[len(bounds)-1])
	if err != nil {
		return BudgetAdherenceRow{}, err
	}
	if row.AnnualSpent > row.AnnualLimit {
		row.AnnualOver = row.AnnualSpent - row.AnnualLimit
	}
	row.AnnualState = adherenceState(row.AnnualSpent, row.AnnualLimit)
	row.AnnualPercent = annualPercent(row.AnnualSpent, row.AnnualLimit)
	return row, nil
}

// BudgetVariance holds the budget-variance report for a reporting window together
// with the names of budgets that could not be worked out (for instance because an
// exchange rate is missing).
type BudgetVariance struct {
	Report  spendmix.Report
	LeftOut []string
}

// BuildBudgetVariance compares each budget's actual spend over [from, to) against
// its planned limit for that same window, both in rates.Base. Budgets are labelled
// by their own name (falling back to category name when unnamed), and any budget
// whose limit or spend cannot be evaluated is named in LeftOut rather than dropped
// silently (#547).
func BuildBudgetVariance(budgets []domain.Budget, all budgeting.NettedLedger, cats []domain.Category, from, to time.Time, rates currency.Rates, uncategorizedLabel string) BudgetVariance {
	catName := make(map[string]string, len(cats))
	for _, c := range cats {
		catName[c.ID] = c.Name
	}
	cur := rates.Base
	if cur == "" {
		cur = "USD"
	}
	limits := map[string]int64{}
	spends := map[string]int64{}
	labels := map[string]string{}
	categoryOf := map[string]string{}
	var leftOut []string
	for _, bg := range budgets {
		if bg.IsSaving() {
			continue
		}
		if bg.Limit.Amount <= 0 && len(bg.LimitHistory) == 0 {
			continue
		}
		label := strings.TrimSpace(bg.Name)
		if label == "" {
			label = strings.TrimSpace(catName[bg.CategoryID])
		}
		if label == "" {
			label = uncategorizedLabel
		}
		planned, err := budgetPlanForWindow(bg, from, to, rates)
		if err != nil {
			leftOut = append(leftOut, label)
			continue
		}
		if planned.Amount <= 0 {
			continue
		}
		activeStart, active := budgeting.ActiveRange(bg, from, to)
		if !active {
			continue
		}
		sp, err := budgeting.Spent(bg, all, activeStart, to, rates)
		if err != nil {
			leftOut = append(leftOut, label)
			continue
		}
		spBase, err := rates.Convert(sp, cur)
		if err != nil {
			leftOut = append(leftOut, label)
			continue
		}
		limits[bg.ID] = planned.Amount
		spends[bg.ID] = spBase.Amount
		labels[bg.ID] = label
		categoryOf[bg.ID] = bg.CategoryID
	}
	slices.Sort(leftOut)
	return BudgetVariance{
		Report:  spendmix.Compare(limits, spends, labels, categoryOf),
		LeftOut: leftOut,
	}
}

// budgetPlanForWindow sums a budget's planned limit over [from, to) in rates.Base,
// using the same cumulative monthly telescoping as budgeting.BuildAnnualGrid so
// whole months add up to exact period equivalents without penny drift and partial
// months are prorated by calendar days (#547).
func budgetPlanForWindow(b domain.Budget, from, to time.Time, rates currency.Rates) (money.Money, error) {
	cur := rates.Base
	if cur == "" {
		cur = "USD"
	}
	fromDay := dateutil.CalendarDayUTC(from)
	toDay := dateutil.CalendarDayUTC(to)
	if !toDay.After(fromDay) {
		return money.Zero(cur), fmt.Errorf("report budget %q: window must end after it starts", b.ID)
	}
	firstMonth := time.Date(fromDay.Year(), fromDay.Month(), 1, 0, 0, 0, 0, time.UTC)
	total := money.Zero(cur)
	for m, monthStart := 0, firstMonth; monthStart.Before(toDay); m, monthStart = m+1, monthStart.AddDate(0, 1, 0) {
		monthEnd := monthStart.AddDate(0, 1, 0)
		coveredStart := monthStart
		if fromDay.After(coveredStart) {
			coveredStart = fromDay
		}
		coveredEnd := monthEnd
		if toDay.Before(coveredEnd) {
			coveredEnd = toDay
		}
		if !coveredEnd.After(coveredStart) {
			continue
		}
		monthDays := int64(dateutil.DaysBetween(monthStart, monthEnd))
		for _, span := range budgeting.PlanLimitSpans(b, monthStart, coveredStart, coveredEnd) {
			baseLimit, err := budgeting.BudgetBaseAt(b, span.LimitAt)
			if err != nil {
				return money.Zero(cur), err
			}
			if baseLimit.Currency == "" {
				baseLimit.Currency = cur
			}
			yearly, err := budgeting.PeriodEquivalent(baseLimit, budgeting.RhythmOn(b, span.LimitAt), domain.PeriodYearly)
			if err != nil {
				return money.Zero(cur), err
			}
			yearlyBase, err := rates.Convert(yearly, cur)
			if err != nil {
				return money.Zero(cur), err
			}
			prevCum, err := money.MulDiv(yearlyBase.Amount, int64(m), 12, money.RoundHalfAwayFromZero)
			if err != nil {
				return money.Zero(cur), err
			}
			currCum, err := money.MulDiv(yearlyBase.Amount, int64(m+1), 12, money.RoundHalfAwayFromZero)
			if err != nil {
				return money.Zero(cur), err
			}
			diff, err := money.Sub(currCum, prevCum)
			if err != nil {
				return money.Zero(cur), err
			}
			planBase := money.New(diff, cur)
			spanDays := int64(dateutil.DaysBetween(span.Start, span.End))
			if spanDays < monthDays {
				planBase, err = planBase.MulDiv(spanDays, monthDays, money.RoundHalfAwayFromZero)
				if err != nil {
					return money.Zero(cur), err
				}
			}
			if total, err = total.Add(planBase); err != nil {
				return money.Zero(cur), err
			}
		}
	}
	return total, nil
}

// annualPercent returns the clamped whole-percent [0, 100] progress of spent
// against a positive limit, truncated toward zero. Clamping before scaling
// avoids int64 overflow when spent >> limit and avoids negative widths when
// net refunds leave spent below zero.
func annualPercent(spent, limit int64) int64 {
	if limit <= 0 || spent <= 0 {
		return 0
	}
	if spent >= limit {
		return 100
	}
	pct, _ := money.MulDiv(spent, 100, limit, money.RoundTowardZero)
	return pct
}

func adherenceState(spent, limit int64) AdherenceState {
	switch {
	case spent == 0:
		return AdherenceQuiet
	case spent <= limit:
		return AdherenceWithin
	case spent-limit <= limit/10:
		return AdherenceNear
	default:
		return AdherenceOver
	}
}
