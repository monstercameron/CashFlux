// SPDX-License-Identifier: MIT

package budgetview

import (
	"sort"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// OverageContributor is one ranked line explaining why the month's total
// spending differed from the monthly plan (#119).
type OverageContributor struct {
	// Kind is "over", "under", "unbudgeted", or "uncategorized".
	Kind       string
	BudgetID   string
	CategoryID string
	Label      string
	// DeltaMinor is always positive: overage amount for "over"/"unbudgeted"/
	// "uncategorized", or savings offset for "under".
	DeltaMinor int64
	SpentMinor int64
	PlanMinor  int64
	// Period, NativeSpentMinor, and NativePlanMinor carry the budget's own
	// cadence figures (e.g. quarterly $630 of $600) alongside the calendar-month
	// figures so Explain overage can explain both periods clearly (#235).
	Period           domain.Period
	NativeSpentMinor int64
	NativePlanMinor  int64
}

// OverageBreakdown reconciles total monthly spending against the monthly plan:
// NetOverageMinor == TotalSpentMinor - TotalPlanMinor == sum(Over) - sum(Under) + sum(Unbudgeted).
type OverageBreakdown struct {
	Currency        string
	TotalSpentMinor int64
	TotalPlanMinor  int64
	NetOverageMinor int64
	OverItems       []OverageContributor
	UnderItems      []OverageContributor
	UnbudgetedItems []OverageContributor
}

// BuildOverageBreakdown computes a deterministic, AI-free explanation of the
// net monthly overage from evaluated spending statuses and eligible unbudgeted
// spending (including uncategorized expenses).
func BuildOverageBreakdown(statuses []budgeting.Status, unbudgeted budgeting.Unbudgeted, catNames map[string]string, baseCurrency string) OverageBreakdown {
	out := OverageBreakdown{Currency: baseCurrency}
	for _, s := range statuses {
		if s.Error != nil || s.Budget.IsSaving() {
			continue
		}
		plan := s.Limit.Amount
		if s.Budget.TrackingOnly {
			plan = 0
		}
		spent := s.Spent.Amount
		out.TotalPlanMinor += plan
		out.TotalSpentMinor += spent
		diff := spent - plan
		label := s.Budget.Name
		if label == "" {
			label = catNames[s.Budget.CategoryID]
		}
		switch {
		case diff > 0:
			out.OverItems = append(out.OverItems, OverageContributor{
				Kind:       "over",
				BudgetID:   s.Budget.ID,
				CategoryID: s.Budget.CategoryID,
				Label:      label,
				DeltaMinor: diff,
				SpentMinor: spent,
				PlanMinor:  plan,
			})
		case diff < 0:
			out.UnderItems = append(out.UnderItems, OverageContributor{
				Kind:       "under",
				BudgetID:   s.Budget.ID,
				CategoryID: s.Budget.CategoryID,
				Label:      label,
				DeltaMinor: -diff,
				SpentMinor: spent,
				PlanMinor:  plan,
			})
		}
	}
	for _, item := range unbudgeted.Categories {
		amt := item.Amount.Amount
		if amt <= 0 {
			continue
		}
		out.TotalSpentMinor += amt
		kind := "unbudgeted"
		label := catNames[item.CategoryID]
		if label == "" {
			label = item.Name
		}
		if item.CategoryID == "" {
			kind = "uncategorized"
			label = "Uncategorized"
		} else if label == "" {
			label = item.CategoryID
		}
		out.UnbudgetedItems = append(out.UnbudgetedItems, OverageContributor{
			Kind:       kind,
			CategoryID: item.CategoryID,
			Label:      label,
			DeltaMinor: amt,
			SpentMinor: amt,
		})
	}
	out.NetOverageMinor = out.TotalSpentMinor - out.TotalPlanMinor

	sortDesc := func(items []OverageContributor) {
		sort.SliceStable(items, func(i, j int) bool {
			if items[i].DeltaMinor != items[j].DeltaMinor {
				return items[i].DeltaMinor > items[j].DeltaMinor
			}
			return items[i].Label < items[j].Label
		})
	}
	sortDesc(out.OverItems)
	sortDesc(out.UnderItems)
	sortDesc(out.UnbudgetedItems)
	return out
}

// MonthlyOverageInput supplies the exact selected-window inputs used by the
// Budgets headline so Explain overage reconciles to the headline cent-for-cent
// across mixed cadences and overlapping budgets (#167).
type MonthlyOverageInput struct {
	Ledger     budgeting.NettedLedger
	Categories []domain.Category
	Statuses   []budgeting.Status
	Start, End time.Time
	Now        time.Time
	Rates      currency.Rates
	Base       string
	CatNames   map[string]string
}

// WindowMonthlyPlanByBudget returns each evaluable non-saving budget's
// monthly-equivalent plan over [start, end), matching budgetSummaryWindowPlan.
func WindowMonthlyPlanByBudget(statuses []budgeting.Status, start, end time.Time, rates currency.Rates) map[string]int64 {
	plans := make(map[string]int64, len(statuses))
	if !end.After(start) {
		return plans
	}
	firstMonth := time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, start.Location())
	for monthStart := firstMonth; monthStart.Before(end); monthStart = monthStart.AddDate(0, 1, 0) {
		monthEnd := monthStart.AddDate(0, 1, 0)
		coveredStart := start
		if monthStart.After(coveredStart) {
			coveredStart = monthStart
		}
		coveredEnd := end
		if monthEnd.Before(coveredEnd) {
			coveredEnd = monthEnd
		}
		if !coveredEnd.After(coveredStart) {
			continue
		}
		coveredDays := int64(coveredEnd.Sub(coveredStart).Hours() / 24)
		monthDays := int64(monthEnd.Sub(monthStart).Hours() / 24)
		if monthDays <= 0 {
			continue
		}
		for _, s := range statuses {
			if s.Error != nil || s.Budget.IsSaving() {
				continue
			}
			if s.Budget.TrackingOnly {
				plans[s.Budget.ID] += 0
				continue
			}
			b := s.Budget
			base, err := budgeting.BudgetBaseAt(b, monthStart)
			if !s.Start.IsZero() && s.Start.Equal(monthStart) && s.Base.Currency != "" {
				base = s.Base
			}
			if err != nil {
				continue
			}
			b.Limit = base
			norm, _ := budgeting.NormalizeBudgets([]domain.Budget{b}, domain.PeriodMonthly, rates)
			if len(norm.Lines) == 0 {
				continue
			}
			amt := norm.Lines[0].Amount
			if coveredDays < monthDays {
				if scaled, err := amt.MulDiv(coveredDays, monthDays, money.RoundHalfAwayFromZero); err == nil {
					amt = scaled
				}
			}
			plans[s.Budget.ID] += amt.Amount
		}
	}
	return plans
}

// WindowAttributedSpendByBudget counts each eligible transaction in [start, end)
// once across the union of evaluable spending budgets, keyed by winning budget ID.
func WindowAttributedSpendByBudget(ledger budgeting.NettedLedger, categories []domain.Category, statuses []budgeting.Status, start, end, now time.Time, rates currency.Rates, base string) map[string]int64 {
	spent := make(map[string]int64, len(statuses))
	if !end.After(start) || (!now.IsZero() && now.Before(start)) {
		return spent
	}
	budgets := make([]domain.Budget, 0, len(statuses))
	for _, s := range statuses {
		if s.Error == nil && !s.Budget.IsSaving() {
			budgets = append(budgets, s.Budget)
		}
	}
	union := budgeting.PrepareSpendUnion(categories, budgets)
	for _, txn := range ledger {
		if txn.Date.Before(start) || !txn.Date.Before(end) {
			continue
		}
		byBudget, matched, _ := union.AttributedContribution(budgeting.WholeIn(txn, rates, base))
		if !matched {
			continue
		}
		for bid, amt := range byBudget {
			conv, err := rates.Convert(amt, base)
			if err != nil {
				continue
			}
			spent[bid] += conv.Amount
		}
	}
	return spent
}

// BuildMonthlyOverageBreakdown explains the exact net monthly overage shown on
// the Budgets headline (#167), using the same calendar-month spending population
// (single-counted across overlapping budgets) and monthly-equivalent plans.
func BuildMonthlyOverageBreakdown(in MonthlyOverageInput) OverageBreakdown {
	base := in.Base
	if base == "" {
		base = in.Rates.Base
	}
	plans := WindowMonthlyPlanByBudget(in.Statuses, in.Start, in.End, in.Rates)
	spentByBudget := WindowAttributedSpendByBudget(in.Ledger, in.Categories, in.Statuses, in.Start, in.End, in.Now, in.Rates, base)

	budgets := make([]domain.Budget, 0, len(in.Statuses))
	normalizedStatuses := make([]budgeting.Status, 0, len(in.Statuses))
	nativeByID := make(map[string]budgeting.Status, len(in.Statuses))
	for _, s := range in.Statuses {
		if s.Error != nil || s.Budget.IsSaving() {
			continue
		}
		nativeByID[s.Budget.ID] = s
		budgets = append(budgets, s.Budget)
		st := s
		st.Limit = money.New(plans[s.Budget.ID], base)
		st.Spent = money.New(spentByBudget[s.Budget.ID], base)
		normalizedStatuses = append(normalizedStatuses, st)
	}
	var unbudgeted budgeting.Unbudgeted
	if in.Now.IsZero() || !in.Now.Before(in.Start) {
		unbEnd := budgeting.UnbudgetedCutoffEnd(in.Start, in.End, in.Now)
		if u, err := budgeting.ComputeUnbudgeted(budgets, in.Categories, in.Ledger, in.Start, unbEnd, in.Rates); err == nil {
			unbudgeted = u
		}
	}
	out := BuildOverageBreakdown(normalizedStatuses, unbudgeted, in.CatNames, base)
	attachNative := func(items []OverageContributor) {
		for i := range items {
			if orig, ok := nativeByID[items[i].BudgetID]; ok {
				items[i].Period = orig.Budget.Period
				items[i].NativeSpentMinor = orig.Spent.Amount
				items[i].NativePlanMinor = orig.Limit.Amount
			}
		}
	}
	attachNative(out.OverItems)
	attachNative(out.UnderItems)
	return out
}
