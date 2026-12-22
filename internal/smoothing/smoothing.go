// SPDX-License-Identifier: MIT

// Package smoothing implements annual/quarterly bill smoothing (sinking-fund
// accrual) for recurring cash flows (XC3). A large yearly premium that lands in
// one budget period is really a small monthly cost of living; smoothing spreads
// it so the off periods accrue a virtual monthly set-aside and the landing period
// reads roughly on-pace instead of a large one-period blowout.
//
// The package is pure (no syscall/js): it computes the per-month accrual, detects
// which periods a bill lands in, and identifies the system-managed sinking-fund
// goal that holds the set-aside. Persistence, goal creation, and UI live in the
// layers above.
package smoothing

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// GoalCustomKey is the Goal.Custom entry that marks a goal as the system-managed
// sinking fund for a smoothed recurring. Its value is the owning recurring's ID.
// Readers use IsSmoothingGoal / SmoothingGoalFor rather than the raw key.
const GoalCustomKey = "smoothingRecurringID"

// MonthlyAccrual returns the virtual per-month set-aside (a positive magnitude in
// minor units) for a smoothed recurring: a yearly amount divided across twelve
// months, a quarterly amount across three. It returns 0 when the recurring does
// not smooth (flag off, or a cadence with no off periods to accrue across).
func MonthlyAccrual(r domain.Recurring) int64 {
	if !r.Smooths() {
		return 0
	}
	eq := r.MonthlyEquivalent()
	if eq < 0 {
		eq = -eq
	}
	return eq
}

// OccurrencesIn returns the recurring's due dates that fall within the half-open
// window [start, end), ordered ascending, on either side of NextDue. A degenerate
// or empty window returns nil.
func OccurrencesIn(r domain.Recurring, start, end time.Time) []time.Time {
	if !end.After(start) {
		return nil
	}
	return r.DueDates(start, end.Add(-1))
}

// LandsIn reports whether a smoothed recurring's bill lands within [start, end) —
// the "landing period" whose posted spend the accrued fund offsets. Non-smoothed
// recurrings never land (they are not smoothed at all).
func LandsIn(r domain.Recurring, start, end time.Time) bool {
	if !r.Smooths() {
		return false
	}
	return len(OccurrencesIn(r, start, end)) > 0
}

// IsSmoothingGoal reports whether a goal is a system-managed sinking fund created
// for a smoothed recurring (it carries the GoalCustomKey marker).
func IsSmoothingGoal(g domain.Goal) bool {
	if g.Custom == nil {
		return false
	}
	v, ok := g.Custom[GoalCustomKey]
	if !ok {
		return false
	}
	s, ok := v.(string)
	return ok && s != ""
}

// SmoothingRecurringID returns the recurring ID a system-managed sinking-fund goal
// belongs to, or "" when the goal is not a smoothing goal.
func SmoothingRecurringID(g domain.Goal) string {
	if g.Custom == nil {
		return ""
	}
	if s, ok := g.Custom[GoalCustomKey].(string); ok {
		return s
	}
	return ""
}

// SmoothingGoalFor returns the system-managed sinking-fund goal owned by
// recurringID, and true when one exists among goals.
func SmoothingGoalFor(goals []domain.Goal, recurringID string) (domain.Goal, bool) {
	for _, g := range goals {
		if SmoothingRecurringID(g) == recurringID {
			return g, true
		}
	}
	return domain.Goal{}, false
}
