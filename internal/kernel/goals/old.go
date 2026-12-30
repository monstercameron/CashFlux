// SPDX-License-Identifier: MIT

package goals

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/money"
)

// OldAPI is what the screen that the new page replaces does. It goes away with that screen.
type OldAPI interface {
	// Save is API.SetAside, and tells which part of the way was passed.
	Save(ctx context.Context, aside SetAside) (Saved, error)
	// TakeBackLast is API.TakeBack for what was set aside last. An opening amount is never taken
	// back. Nothing changes when there is nothing to take back.
	TakeBackLast(ctx context.Context, goalID string) (TakenBack, error)
}

// NewOld returns the commands of the old screen on k.
func NewOld(k *kernel.Kernel) OldAPI { return service{k} }

// Saved is the outcome of Save.
type Saved struct {
	Aside
	// Milestone is the highest of 25, 50, 75 and 100 percent that was passed, or zero. It is also
	// zero when a missing exchange rate leaves the share unknown.
	Milestone int
}

// TakenBack is the outcome of TakeBackLast.
type TakenBack struct {
	kernel.Receipt
	// Amount is nil when there was nothing to take back.
	Amount *money.Money
}

func (s service) Save(ctx context.Context, aside SetAside) (Saved, error) {
	var saved Saved
	receipt, err := s.do(ctx, "goals.set-aside", func(tx *kernel.Tx) error {
		saved = Saved{}
		before, after, rates, err := setAside(tx, aside, false)
		if err != nil {
			return err
		}
		saved.Reached = reached(after, rates, tx.Now()) && !reached(before, rates, tx.Now())
		saved.Milestone = milestone(before, after, rates)
		return nil
	})
	if err != nil {
		return Saved{}, err
	}
	saved.Receipt = receipt
	return saved, nil
}

func (s service) TakeBackLast(ctx context.Context, goalID string) (TakenBack, error) {
	var out TakenBack
	receipt, err := s.do(ctx, "goals.take-back", func(tx *kernel.Tx) error {
		out = TakenBack{}
		goal, err := goalbook.Require(tx, goalID, tx.Today())
		if err != nil {
			return err
		}
		for i := len(goal.Contributions) - 1; i >= 0; i-- {
			if !goal.Contributions[i].Opening {
				out.Amount = &goal.Contributions[i].Amount
				return takeBack(tx, goal, i)
			}
		}
		return nil
	})
	if err != nil {
		return TakenBack{}, err
	}
	out.Receipt = receipt
	return out, nil
}

func milestone(before, after domain.Goal, rates currency.Rates) int {
	was, wasErr := goals.EvaluateCoverage(before, rates)
	now, nowErr := goals.EvaluateCoverage(after, rates)
	if wasErr != nil || nowErr != nil {
		return 0
	}
	return goals.MilestoneCrossed(was.CoveragePercent, now.CoveragePercent)
}
