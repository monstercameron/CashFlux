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
	// smoothed holds only active negative smoothing bills tracked by budget.
	smoothed []domain.Recurring
	// recurring holds all active negative recurring bills tracked by budget (smoothing and transfer-matchable).
	recurring []domain.Recurring
	// hasBills is true when recurring contains a non-smoothing bill that may be paid by transfer.
	hasBills bool
	// byMonth holds only transactions in records.byMonth that can match budget (nil when smoothing
	// items exist or records.byMonth is absent).
	byMonth *monthIndex
}

type seriesBudgets struct {
	hasSmoothed bool
	transfers   *monthIndex
	plans       []budgetPlan
}

func activeBills(all []domain.Recurring) []domain.Recurring {
	var out []domain.Recurring
	for _, r := range all {
		if r.Active() && r.Amount.IsNegative() && r.CategoryID != "" {
			out = append(out, r)
		}
	}
	return out
}

func recurringFor(b domain.Budget, covers map[string]bool, bills []domain.Recurring) (smoothed, all []domain.Recurring, hasBills bool) {
	for _, r := range bills {
		if b.TracksCategory(r.CategoryID) || covers[r.CategoryID] {
			all = append(all, r)
			if r.Smooths() {
				smoothed = append(smoothed, r)
			} else {
				hasBills = true
			}
		}
	}
	return smoothed, all, hasBills
}

func hasOutgoingTransfer(txns []domain.Transaction) bool {
	for i := range txns {
		if txns[i].IsTransfer() && txns[i].Amount.IsNegative() && txns[i].CountsInReports() {
			return true
		}
	}
	return false
}

func (sb *seriesBudgets) hasTransferIn(start, end time.Time) (has, known bool) {
	if sb == nil || sb.transfers == nil {
		return false, false
	}
	if !sb.transfers.since.IsZero() && start.Before(sb.transfers.since) {
		return false, false
	}
	return len(sb.transfers.between(start, end)) > 0, true
}

func buildSeriesBudgets(records Records) *seriesBudgets {
	sb := &seriesBudgets{}
	bills := activeBills(records.View.Recurring)
	for _, r := range bills {
		if r.Smooths() {
			sb.hasSmoothed = true
			break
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
	var tagPlans, billPlans []int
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
		planSmooth, planRec, hasBill := recurringFor(b, covers, bills)
		sb.plans = append(sb.plans, budgetPlan{budget: b, cats: slimCats, smoothed: planSmooth, recurring: planRec, hasBills: hasBill})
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
		if hasBill {
			billPlans = append(billPlans, idx)
		}
	}
	if sb.hasSmoothed || records.byMonth == nil || len(sb.plans) == 0 {
		return sb
	}
	partitionByBudget(sb, records.byMonth, catToPlans, tagPlans, billPlans)
	return sb
}

// partitionByBudget splits src into one monthIndex per budget plan without extra copies, using
// src.spans (already grouped and sorted by calendar month).
func partitionByBudget(sb *seriesBudgets, src *monthIndex, catToPlans map[string][]int, tagPlans, billPlans []int) {
	n := len(sb.plans)
	counts := make([]int, n)
	transferCount := 0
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
		if t.IsTransfer() && t.Amount.IsNegative() {
			for _, pi := range billPlans {
				emit(pi)
			}
			return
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
		t := &src.flat[i]
		if t.IsTransfer() && t.Amount.IsNegative() && t.CountsInReports() {
			transferCount++
		}
		forEachMatch(t, func(pi int) { counts[pi]++ })
	}
	txIdx := &monthIndex{since: src.since}
	if transferCount > 0 {
		txIdx.flat = make([]domain.Transaction, 0, transferCount)
		txIdx.spans = make([]monthSpan, 0, len(src.spans))
	}
	sb.transfers = txIdx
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
		txStart := len(txIdx.flat)
		for j := sp.start; j < sp.end; j++ {
			t := &src.flat[j]
			if transferCount > 0 && t.IsTransfer() && t.Amount.IsNegative() && t.CountsInReports() {
				txIdx.flat = append(txIdx.flat, *t)
			}
			forEachMatch(t, func(pi int) {
				indices[pi].flat = append(indices[pi].flat, *t)
			})
		}
		if end := len(txIdx.flat); end > txStart {
			txIdx.spans = append(txIdx.spans, monthSpan{ym: sp.ym, start: txStart, end: end})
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
