// SPDX-License-Identifier: MIT

package budgetview

import (
	"sort"

	"github.com/monstercameron/CashFlux/internal/budgeting"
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
