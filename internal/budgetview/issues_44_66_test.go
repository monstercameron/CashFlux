// SPDX-License-Identifier: MIT

package budgetview

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestHeroSummarySeparatesUnderfundedSavingsFromOverBudget(t *testing.T) {
	statuses := []budgeting.Status{
		{Budget: domain.Budget{ID: "s1", Direction: domain.DirectionSpend}, State: budgeting.StateOver},
		{Budget: domain.Budget{ID: "s2", Direction: domain.DirectionSpend}, State: budgeting.StateOver},
		{Budget: domain.Budget{ID: "s3", Direction: domain.DirectionSpend}, State: budgeting.StateOver},
		{Budget: domain.Budget{ID: "sav1", Direction: domain.DirectionSave}, State: budgeting.StateOver},
	}
	h := BuildHeroSummary(statuses, 10000, 20000, 50, false, false)
	if h.OverBudget != 3 || h.NeedsFunding != 1 || h.NeedsAttention != 4 {
		t.Fatalf("HeroSummary = %+v, want OverBudget=3 NeedsFunding=1 NeedsAttention=4", h)
	}
	if MatchesHealthFilter(statuses[3], string(FilterOver)) {
		t.Fatal("underfunded saving target must not match FilterOver")
	}
	if !MatchesHealthFilter(statuses[3], string(FilterNeedsAttention)) {
		t.Fatal("underfunded saving target must match FilterNeedsAttention")
	}
}
