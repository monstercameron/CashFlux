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
	// cats holds only the categories of budget and those below them (nil for tag-only budgets).
	cats []domain.Category
	// smoothed holds only the bills tracked by budget that are or were spread over months.
	smoothed []domain.Recurring
	// hasBills is true when budget tracks a non-smoothing bill that may be paid by transfer.
	hasBills bool
	// byMonth holds only transactions in records.byMonth that can match budget (nil when smoothing
	// items exist or records.byMonth is absent).
	byMonth *monthIndex
}

type seriesBudgets struct {
	transfers *monthIndex // the outgoing transfers, nil like budgetPlan.byMonth
	plans     []budgetPlan
}

// limits reports whether a budget can limit spending on at least some day (tracking-only budgets never do).
func limits(b domain.Budget) bool { return !b.TrackingOnly }

// paidBills are the bills of a household, also those that no budget tracks: they share the payments of a debt with the others. Those
// that stopped are among them, because the months in which they ran still count them. See budgeting.EvaluateViewBudget.
func paidBills(all []domain.Recurring) []domain.Recurring {
	var out []domain.Recurring
	for _, r := range all {
		if r.Amount.IsNegative() {
			out = append(out, r)
		}
	}
	return out
}

func recurringFor(b domain.Budget, accounts []domain.Account, covers map[string]bool, bills []domain.Recurring) (smoothed []domain.Recurring, hasBills bool) {
	for _, r := range bills {
		if budgeting.CountsBillEver(b, r, accounts, covers) {
			if r.EverSpread() {
				smoothed = append(smoothed, r)
			} else {
				hasBills = true
			}
		}
	}
	return smoothed, hasBills
}

func isOutgoingTransfer(t *domain.Transaction) bool {
	return t.IsTransfer() && t.Amount.IsNegative() && t.CountsInReports()
}

// transferredOut reports whether money was transferred out of an account in [start, end). txns are the ones to
// look through when no index covers start.
func (sb *seriesBudgets) transferredOut(start, end time.Time, txns []domain.Transaction) bool {
	if sb != nil && sb.transfers.covers(start) {
		return len(sb.transfers.between(start, end)) > 0
	}
	for i := range txns {
		if isOutgoingTransfer(&txns[i]) {
			return true
		}
	}
	return false
}

func buildSeriesBudgets(records Records) *seriesBudgets {
	sb := &seriesBudgets{}
	bills, accounts := paidBills(records.View.Recurring), records.View.Accounts
	if len(accounts) == 0 {
		accounts = records.Accounts
	}
	byID := make(map[string]domain.Category, len(records.View.Categories))
	for _, c := range records.View.Categories {
		byID[c.ID] = c
	}
	byCategory := map[string][]int{} // the plans that track a category
	for _, b := range records.Budgets {
		if !limits(b) {
			continue
		}
		n, plan := len(sb.plans), budgetPlan{budget: b}
		covers := categorytree.DescendantsOfAll(records.View.Categories, b.TrackedCategoryIDs())
		for _, id := range b.TrackedCategoryIDs() {
			byCategory[id] = append(byCategory[id], n)
			if c, ok := byID[id]; ok && !covers[id] {
				plan.cats = append(plan.cats, c)
			}
		}
		for id := range covers {
			byCategory[id] = append(byCategory[id], n)
			if c, ok := byID[id]; ok {
				plan.cats = append(plan.cats, c)
			}
		}
		plan.smoothed, plan.hasBills = recurringFor(b, accounts, covers, bills)
		sb.plans = append(sb.plans, plan)
	}
	if records.byMonth != nil && len(sb.plans) > 0 && !slices.ContainsFunc(bills, domain.Recurring.EverSpread) {
		sb.partition(records.byMonth, byCategory)
	}
	return sb
}

// partition gives every plan the transactions that can match its budget, each of them once.
func (sb *seriesBudgets) partition(src *monthIndex, byCategory map[string][]int) {
	sb.transfers = &monthIndex{since: src.since}
	share := len(src.flat) / len(sb.plans) // a start for the size of a plan
	for n := range sb.plans {
		sb.plans[n].byMonth = &monthIndex{since: src.since, flat: make([]domain.Transaction, 0, share)}
	}
	last := make([]*domain.Transaction, len(sb.plans)) // what each plan was given last
	for _, span := range src.spans {
		for i := span.start; i < span.end; i++ {
			t := &src.flat[i]
			if !t.CountsInReports() {
				continue
			}
			if isOutgoingTransfer(t) {
				sb.transfers.add(span.ym, t)
			}
			sb.matching(t, byCategory, func(n int) {
				if last[n] != t {
					last[n] = t
					sb.plans[n].byMonth.add(span.ym, t)
				}
			})
		}
	}
}

// matching visits every plan whose budget a transaction can match, some of them more than once.
func (sb *seriesBudgets) matching(t *domain.Transaction, byCategory map[string][]int, visit func(n int)) {
	transfer := isOutgoingTransfer(t)
	for n := range sb.plans {
		if plan := &sb.plans[n]; transfer && plan.hasBills || !transfer && plan.budget.TracksAnyTag(t.Tags) {
			visit(n)
		}
	}
	if transfer {
		return
	}
	if !t.HasSplits() {
		for _, n := range byCategory[t.CategoryID] {
			visit(n)
		}
	}
	for _, part := range t.Splits {
		for _, n := range byCategory[part.CategoryID] {
			visit(n)
		}
	}
}
