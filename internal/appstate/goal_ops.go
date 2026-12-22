// SPDX-License-Identifier: MIT

// Package appstate — goal-specific orchestration methods.
//
// Money is set aside and taken back by internal/kernel/goals.
package appstate

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/money"
)

// CheckInHabitGoal records a check-in for a habit goal if the goal is not yet
// complete and has not already been checked in during now's cadence period (#47).
func (a *App) CheckInHabitGoal(goalID string, now time.Time) (streak int, alreadyDone bool, err error) {
	g, ok, err := a.store.GetGoal(goalID)
	if err != nil {
		return 0, false, fmt.Errorf("appstate: habit check-in: load goal: %w", err)
	}
	if !ok {
		return 0, false, fmt.Errorf("appstate: habit check-in: goal %q not found", goalID)
	}
	if g.EffectiveKind() != domain.GoalKindHabit {
		return 0, false, fmt.Errorf("appstate: habit check-in: goal %q is not a habit goal", goalID)
	}
	prog := goals.EvaluateProgress(g, nil, now)
	if prog.Complete || goals.HabitCheckedInForPeriod(g, now) {
		return prog.Streak, true, nil
	}
	g.CheckIns = append(append([]time.Time(nil), g.CheckIns...), now)
	if err := a.PutGoal(g); err != nil {
		return 0, false, fmt.Errorf("appstate: habit check-in: save goal: %w", err)
	}
	return goals.HabitStreak(g, now), false, nil
}

func (a *App) goalEvaluationRates() currency.Rates {
	settings := a.Settings()
	base := settings.BaseCurrency
	if base == "" {
		base = "USD"
	}
	return currency.Rates{Base: base, Rates: settings.FXRates}
}

// goalCompletionForWrite keeps the existing nonfinancial write-trigger contract.
// Financial completion requires known target-currency coverage on both sides.
func goalCompletionForWrite(goal domain.Goal, rates currency.Rates) (complete, known bool) {
	if !goal.IsFinancial() {
		return goal.CurrentAmount.Amount >= goal.TargetAmount.Amount && goal.TargetAmount.Amount > 0, true
	}
	coverage, err := goals.EvaluateCoverage(goal, rates)
	return err == nil && coverage.Complete, err == nil
}

// storedContributionGoal always reads the current store, rather than accepting a
// form's captured goal as the new record. Missing IDs must never be resurrected.
func (a *App) storedContributionGoal(goalID string) (domain.Goal, error) {
	goal, found, err := a.store.GetGoal(goalID)
	if err != nil {
		return domain.Goal{}, fmt.Errorf("appstate: contribution: load goal: %w", err)
	}
	if found {
		return goal, nil
	}
	return domain.Goal{}, fmt.Errorf("appstate: contribution: goal %q not found", goalID)
}

// GoalContributionRemaining returns the checked saved-only quick-fill amount for
// the current goal. A legacy unspecified zero uses the target currency; nonzero
// currencies are never relabeled to make an otherwise unsupported write possible.
func (a *App) GoalContributionRemaining(goalID string) (money.Money, error) {
	goal, err := a.storedContributionGoal(goalID)
	if err != nil {
		return money.Money{}, err
	}
	if goal.CurrentAmount.Currency == "" && goal.CurrentAmount.Amount == 0 {
		goal.CurrentAmount = money.Zero(goal.TargetAmount.Currency)
	}
	remaining, err := goals.Remaining(goal)
	if err != nil {
		return money.Money{}, fmt.Errorf("appstate: contribution remaining: %w", err)
	}
	return remaining, nil
}

// MarkGoalReviewed stamps the goal's LastReviewedAt to now, clearing its "review due"
// flag until the ReviewCadence elapses again — the goal's version of "I've looked at
// this". A missing goal id is a silent no-op.
func (a *App) MarkGoalReviewed(goalID string) error {
	for _, g := range a.Goals() {
		if g.ID != goalID {
			continue
		}
		g.LastReviewedAt = time.Now()
		if err := a.PutGoal(g); err != nil {
			return fmt.Errorf("appstate: mark goal reviewed: save goal: %w", err)
		}
		return nil
	}
	return nil
}

// SetGoalAllocations replaces a goal's virtual earmarks and persists it. The amounts are
// trusted (the allocate modal caps each to the account's free balance via
// goals.AvailableToEarmarkMinor); zero-amount entries are dropped so cleared rows don't
// linger. No transaction is posted — earmarks never move money.
func (a *App) SetGoalAllocations(goalID string, allocs []domain.GoalAllocation) error {
	for _, g := range a.Goals() {
		if g.ID != goalID {
			continue
		}
		kept := make([]domain.GoalAllocation, 0, len(allocs))
		for _, al := range allocs {
			if al.AccountID != "" && al.Amount.Amount > 0 {
				kept = append(kept, al)
			}
		}
		g.Allocations = kept
		if err := a.PutGoal(g); err != nil {
			return fmt.Errorf("appstate: set goal allocations: save goal: %w", err)
		}
		return nil
	}
	return nil
}

// ResetGoalToZero clears a goal's saved progress back to zero and empties its
// contribution log. Linked ledger transactions are intentionally left untouched —
// they are real money movements the user manages on the Transactions screen; this
// only resets the goal's tracked figure.
func (a *App) ResetGoalToZero(g domain.Goal) error {
	g.CurrentAmount = money.New(0, g.CurrentAmount.Currency)
	g.Contributions = nil
	if err := a.PutGoal(g); err != nil {
		return fmt.Errorf("appstate: reset goal: save goal: %w", err)
	}
	return nil
}
