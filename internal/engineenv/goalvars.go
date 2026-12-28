// SPDX-License-Identifier: MIT

package engineenv

import (
	"cmp"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/money"
)

// GoalVarFields are the per-goal metric suffixes exposed on the surface. Shared with the
// widget/formula catalog so the picker matches the surface.
var GoalVarFields = []string{"target", "saved", "remaining", "percent", "progress", "tasks_done", "tasks_total", "done", "streak", "earmarked", "coverage", "covered_pct"}

// GoalVarBase pairs a goal with the disambiguated variable prefix its values are keyed
// under ("goal_<slug>_"). Single source of truth for per-goal naming.
type GoalVarBase struct {
	Goal   domain.Goal
	Prefix string // e.g. "goal_emergency_"
}

// GoalVarBases returns one entry per named goal, the oldest first, with same-name goals
// disambiguated by a numeric suffix. Goals whose name yields no slug are skipped. An
// explicit VarName wins over the display name (stable across renames).
func GoalVarBases(goals []domain.Goal) []GoalVarBase {
	named := names{}
	out := make([]GoalVarBase, 0, len(goals))
	for _, g := range byAge(goals, func(g domain.Goal) (time.Time, string) { return g.CreatedAt, g.ID }) {
		slug := named.next(cmp.Or(g.VarName, g.Name))
		if slug == "" {
			continue
		}
		out = append(out, GoalVarBase{Goal: g, Prefix: "goal_" + slug + "_"})
	}
	return out
}

// addGoalVars exposes each goal as its own named variables, so a formula or widget can
// reference a specific goal — e.g. goal_emergency_remaining. Each goal contributes,
// keyed by a slug of its name (or explicit VarName):
//
//   - goal_<slug>_target      the goal's target amount (major units, base currency)
//   - goal_<slug>_saved       the amount saved so far
//   - goal_<slug>_remaining   target − saved (0 when reached)
//   - goal_<slug>_percent     saved ÷ target × 100 (financial money %; 0 when target is 0)
//   - goal_<slug>_progress    KIND-AWARE percent complete (money %, to-do %, milestone 0/100,
//     or habit check-in %) — the right progress figure whatever the goal kind
//   - goal_<slug>_tasks_done  number of the goal's linked to-dos that are done
//   - goal_<slug>_tasks_total number of to-dos linked to the goal (all kinds)
//   - goal_<slug>_done        1 when the goal has reached its objective, else 0
//   - goal_<slug>_streak      current habit check-in streak (0 for non-habit goals)
//   - goal_<slug>_earmarked   virtually reserved toward the goal (no txn posted)
//   - goal_<slug>_coverage    saved + earmarked (committed plus reserved-in-place)
//   - goal_<slug>_covered_pct coverage ÷ target × 100 (0 when target is 0)
//
// Money amounts are FX-converted to the base currency. Name collisions are disambiguated
// with a numeric suffix in stable goal order; archived goals still expose their variables.
func addGoalVars(out map[string]float64, d Data, major func(int64) float64, rates currency.Rates) {
	taskIndex := goals.BuildTaskIndex(d.Tasks)
	for _, base := range GoalVarBases(d.Goals) {
		g := base.Goal
		prefix := base.Prefix
		tasks := taskIndex[g.ID]

		// The tasks are those that are linked, for every kind of goal.
		out[prefix+"tasks_done"] = float64(tasks.Done)
		out[prefix+"tasks_total"] = float64(tasks.Total)

		attained, err := goals.Attain(g, tasks, rates, d.Now)
		out[prefix+"streak"] = float64(attained.Streak)
		// Without a rate nobody knows how far a goal is, on Goals as here.
		if err == nil && attained.Known() {
			out[prefix+"progress"], out[prefix+"done"] = float64(attained.Percent), 0
			if attained.Reached {
				out[prefix+"done"] = 1
			}
		}

		targetMinor, targetErr := checkedGoalAmountToBase(g.TargetAmount, rates)
		if targetErr == nil {
			out[prefix+"target"] = major(targetMinor)
		}
		savedAmount := g.CurrentAmount
		if savedAmount.Amount == 0 && savedAmount.Currency == "" {
			savedAmount.Currency = g.TargetAmount.Currency
		}
		savedMinor, savedErr := checkedGoalAmountToBase(savedAmount, rates)
		if savedErr == nil {
			out[prefix+"saved"] = major(savedMinor)
		}
		if targetErr == nil && savedErr == nil {
			if remaining, err := money.Sub(targetMinor, savedMinor); err == nil {
				out[prefix+"remaining"] = major(max(remaining, 0))
			}
			if targetMinor != 0 {
				out[prefix+"percent"] = major(savedMinor) / major(targetMinor) * 100
			} else {
				out[prefix+"percent"] = 0
			}
		}

		allocations, allocationErr := goals.AllocationTotal(g, rates, g.TargetAmount.Currency)
		var earmarkedMinor int64
		if allocationErr == nil {
			earmarkedMinor, allocationErr = checkedGoalAmountToBase(allocations, rates)
		}
		if allocationErr == nil {
			out[prefix+"earmarked"] = major(earmarkedMinor)
		}
		if savedErr == nil && allocationErr == nil {
			if coverageMinor, err := money.Add(savedMinor, earmarkedMinor); err == nil {
				out[prefix+"coverage"] = major(coverageMinor)
				if targetErr == nil {
					if targetMinor != 0 {
						out[prefix+"covered_pct"] = major(coverageMinor) / major(targetMinor) * 100
					} else {
						out[prefix+"covered_pct"] = 0
					}
				}
			}
		}
	}
}

func checkedGoalAmountToBase(amount money.Money, rates currency.Rates) (int64, error) {
	if amount.Amount == 0 && amount.Currency == "" {
		return 0, nil
	}
	return checkedToBase(amount.Amount, amount.Currency, rates)
}
