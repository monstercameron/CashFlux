// SPDX-License-Identifier: MIT

package budgetview

import "github.com/monstercameron/CashFlux/internal/budgeting"

// HealthFilter identifies the quick status lens applied on the Budgets surface.
// Empty string shows every budget; "needs-attention" preserves the legacy
// attention-filter token used by the hero link and existing tests.
type HealthFilter string

const (
	FilterAll            HealthFilter = ""
	FilterNeedsAttention HealthFilter = "needs-attention"
	FilterOver           HealthFilter = "over"
	FilterOnTrack        HealthFilter = "ontrack"
)

// HeroTone drives the semantic accent stripe and verdict pill on the Budgets hero.
type HeroTone string

const (
	HeroToneNeutral   HeroTone = "neutral"
	HeroTonePositive  HeroTone = "positive"
	HeroToneAttention HeroTone = "attention"
	HeroToneDanger    HeroTone = "danger"
)

// HeroSummary is the pure, deterministic glanceable model for the Budgets hero:
// health bucket counts, proportional pulse-bar widths, and top-level plan vs
// spend figures.
type HeroSummary struct {
	Total          int
	OnTrack        int
	NearLimit      int
	NeedsFunding   int
	OverBudget     int
	NeedsAttention int

	OnTrackPct    int
	NearLimitPct  int
	OverBudgetPct int

	Spent           int64
	TrackedSpent    int64
	UnbudgetedSpent int64
	Plan            int64
	Remaining    int64 // Plan - Spent (negative when over plan)
	OverPlan     bool  // true when Spent > Plan && Plan > 0
	UsedPct      int   // HeadlineUsedPercent(Spent, Plan) — uncapped for display (#116)
	ElapsedPct   int   // 0..100 elapsed percentage of the viewed period
	Tone         HeroTone
	Historical   bool
	FuturePeriod bool
}

// BuildHeroSummary computes the glanceable Budgets hero model from the evaluated
// statuses and normalized monthly plan/spend totals.
func BuildHeroSummary(statuses []budgeting.Status, spent, plan int64, elapsedPct int, historical, futurePeriod bool) HeroSummary {
	return BuildHeroSummaryWithUnbudgeted(statuses, spent, 0, plan, elapsedPct, historical, futurePeriod)
}

// BuildHeroSummaryWithUnbudgeted computes the hero summary reconciling both
// tracked budget spending and eligible unbudgeted spending against the plan (#93).
func BuildHeroSummaryWithUnbudgeted(statuses []budgeting.Status, trackedSpent, unbudgetedSpent, plan int64, elapsedPct int, historical, futurePeriod bool) HeroSummary {
	if elapsedPct < 0 {
		elapsedPct = 0
	}
	if elapsedPct > 100 {
		elapsedPct = 100
	}
	if unbudgetedSpent < 0 {
		unbudgetedSpent = 0
	}
	spent := trackedSpent + unbudgetedSpent
	s := HeroSummary{
		Total:           len(statuses),
		Spent:           spent,
		TrackedSpent:    trackedSpent,
		UnbudgetedSpent: unbudgetedSpent,
		Plan:            plan,
		Remaining:       plan - spent,
		OverPlan:        plan > 0 && spent > plan,
		UsedPct:         HeadlineUsedPercent(spent, plan),
		ElapsedPct:      elapsedPct,
		Historical:      historical,
		FuturePeriod:    futurePeriod,
		Tone:            HeroToneNeutral,
	}
	if s.Total == 0 {
		return s
	}

	for _, st := range statuses {
		switch {
		case st.State == budgeting.StateOver && st.Budget.IsSaving():
			s.NeedsFunding++
		case st.State == budgeting.StateOver:
			s.OverBudget++
		case st.State == budgeting.StateNear:
			s.NearLimit++
		default:
			s.OnTrack++
		}
		if budgeting.NeedsViewAttention(st) {
			s.NeedsAttention++
		}
	}

	// Proportional pulse-bar segments summing to 100 when there is at least 1 budget.
	// Underfunded savings targets share the amber attention segment so they do not
	// masquerade as overspent spending budgets (#66).
	attentionCount := s.NearLimit + s.NeedsFunding
	s.OverBudgetPct = (s.OverBudget * 100) / s.Total
	s.NearLimitPct = (attentionCount * 100) / s.Total
	s.OnTrackPct = 100 - s.OverBudgetPct - s.NearLimitPct
	if s.OnTrack == 0 && s.OnTrackPct > 0 {
		// Reassign rounding remainder to the largest non-empty bucket so an empty
		// bucket never renders a phantom sliver.
		if s.OverBudget >= attentionCount && s.OverBudget > 0 {
			s.OverBudgetPct += s.OnTrackPct
		} else if attentionCount > 0 {
			s.NearLimitPct += s.OnTrackPct
		}
		s.OnTrackPct = 0
	}

	switch {
	case s.OverBudget > 0 || s.OverPlan:
		s.Tone = HeroToneDanger
	case s.NearLimit > 0 || s.NeedsFunding > 0 || s.NeedsAttention > 0:
		s.Tone = HeroToneAttention
	default:
		s.Tone = HeroTonePositive
	}
	return s
}

// NormalizeHealthFilter maps raw atom strings to one of the known HealthFilter values.
func NormalizeHealthFilter(raw string) HealthFilter {
	switch HealthFilter(raw) {
	case FilterNeedsAttention:
		return FilterNeedsAttention
	case FilterOver:
		return FilterOver
	case FilterOnTrack:
		return FilterOnTrack
	default:
		return FilterAll
	}
}

// MatchesHealthFilter reports whether a budget status satisfies the chosen
// quick status filter lens.
func MatchesHealthFilter(st budgeting.Status, filter string) bool {
	switch HealthFilter(filter) {
	case FilterAll:
		return true
	case FilterNeedsAttention:
		return budgeting.NeedsViewAttention(st)
	case FilterOver:
		return st.State == budgeting.StateOver && !st.Budget.IsSaving()
	case FilterOnTrack:
		return st.State != budgeting.StateOver && st.State != budgeting.StateNear && !budgeting.NeedsViewAttention(st)
	default:
		// Preserve strict legacy behavior: unknown non-empty filter strings match nothing.
		return false
	}
}
