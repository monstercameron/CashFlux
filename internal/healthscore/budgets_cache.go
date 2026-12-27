// SPDX-License-Identifier: MIT

package healthscore

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// budgetPlan holds precomputed per-budget metadata and matching transactions for a MeasureSeries
// sweep, avoiding repeated category-tree builds and full-window transaction scans across months.
type budgetPlan struct {
	budget domain.Budget
	// cats holds only descendant categories of budget (nil for leaf or tag-only budgets).
	cats []domain.Category
	// byMonth holds only transactions in records.byMonth that can match budget (nil when smoothing
	// items exist or records.byMonth is absent).
	byMonth *monthIndex
}

type seriesBudgets struct {
	smoothed []domain.Recurring
	plans    []budgetPlan
}

func buildSeriesBudgets(records Records) *seriesBudgets {
	sb := &seriesBudgets{}
	for _, r := range records.View.Recurring {
		if r.Active() && r.Amount.IsNegative() && r.Smooths() {
			sb.smoothed = append(sb.smoothed, r)
		}
	}
	if len(records.Budgets) == 0 {
		return sb
	}
	catByID := make(map[string]domain.Category, len(records.View.Categories))
	for _, c := range records.View.Categories {
		catByID[c.ID] = c
	}
	sb.plans = make([]budgetPlan, 0, len(records.Budgets))
	catToPlans := map[string][]int{}
	var tagPlans []int
	for _, b := range records.Budgets {
		if b.TrackingOnly || b.IsSaving() {
			continue
		}
		idx := len(sb.plans)
		covers := categorytree.DescendantsOfAll(records.View.Categories, b.TrackedCategoryIDs())
		var slimCats []domain.Category
		if len(covers) > 0 {
			slimCats = make([]domain.Category, 0, len(covers))
			for id := range covers {
				if c, ok := catByID[id]; ok {
					slimCats = append(slimCats, c)
				}
			}
		}
		sb.plans = append(sb.plans, budgetPlan{budget: b, cats: slimCats})
		for _, id := range b.TrackedCategoryIDs() {
			catToPlans[id] = append(catToPlans[id], idx)
		}
		for id := range covers {
			if !slices.Contains(catToPlans[id], idx) {
				catToPlans[id] = append(catToPlans[id], idx)
			}
		}
		if len(b.TrackedTags) > 0 {
			tagPlans = append(tagPlans, idx)
		}
	}
	if len(sb.smoothed) > 0 || records.byMonth == nil || len(sb.plans) == 0 {
		return sb
	}
	partitionByBudget(sb, records.byMonth, catToPlans, tagPlans)
	return sb
}

// partitionByBudget splits src into one monthIndex per budget plan without extra copies, using
// src.spans (already grouped and sorted by calendar month).
func partitionByBudget(sb *seriesBudgets, src *monthIndex, catToPlans map[string][]int, tagPlans []int) {
	n := len(sb.plans)
	counts := make([]int, n)
	seen := make([]int, n)
	mark := 0
	forEachMatch := func(t *domain.Transaction, visit func(planIdx int)) {
		if !t.CountsInReports() {
			return
		}
		mark++
		emit := func(pi int) {
			if seen[pi] != mark {
				seen[pi] = mark
				visit(pi)
			}
		}
		if len(t.Tags) > 0 {
			for _, pi := range tagPlans {
				if sb.plans[pi].budget.TracksAnyTag(t.Tags) {
					emit(pi)
				}
			}
		}
		if t.HasSplits() {
			for _, sp := range t.Splits {
				for _, pi := range catToPlans[sp.CategoryID] {
					emit(pi)
				}
			}
		} else {
			for _, pi := range catToPlans[t.CategoryID] {
				emit(pi)
			}
		}
	}
	for i := range src.flat {
		forEachMatch(&src.flat[i], func(pi int) { counts[pi]++ })
	}
	indices := make([]*monthIndex, n)
	for i := range n {
		idx := &monthIndex{since: src.since}
		if counts[i] > 0 {
			idx.flat = make([]domain.Transaction, 0, counts[i])
			idx.spans = make([]monthSpan, 0, len(src.spans))
		}
		indices[i] = idx
		sb.plans[i].byMonth = idx
	}
	spanStart := make([]int, n)
	for _, sp := range src.spans {
		for i := range n {
			spanStart[i] = len(indices[i].flat)
		}
		for j := sp.start; j < sp.end; j++ {
			t := &src.flat[j]
			forEachMatch(t, func(pi int) {
				indices[pi].flat = append(indices[pi].flat, *t)
			})
		}
		for i := range n {
			if end := len(indices[i].flat); end > spanStart[i] {
				indices[i].spans = append(indices[i].spans, monthSpan{ym: sp.ym, start: spanStart[i], end: end})
			}
		}
	}
}

func rolloverWindowStart(budget domain.Budget, start time.Time, vp budgeting.ViewPeriod) time.Time {
	first := budget.RolloverStart
	if first.IsZero() {
		first, _ = budgeting.PreviousPeriodRangeAnchored(budget.Period, start, vp.WeekStart, vp.PayCycleAnchor)
	}
	first, _ = budgeting.PeriodRangeAnchored(budget.Period, first, vp.WeekStart, vp.PayCycleAnchor)
	if first.After(start) {
		first = start
	}
	return first
}
