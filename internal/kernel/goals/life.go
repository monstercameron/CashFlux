// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/money"
)

// change plans a change of one goal. A goal that comes back as it was is not saved.
func (s service) change(ctx context.Context, name, goalID string, edit func(*kernel.Tx, domain.Goal) (domain.Goal, error)) (kernel.Receipt, error) {
	return s.do(ctx, name, func(tx *kernel.Tx) error {
		goal, err := goalbook.Require(tx, goalID, tx.Today())
		if err != nil {
			return err
		}
		if goal, err = edit(tx, goal); err != nil {
			return err
		}
		return goalbook.Put(tx, goal)
	})
}

// open refuses a goal that is finished, or not measured in one of some ways.
func open(goal domain.Goal, measured ...Measure) error {
	if len(measured) > 0 && !slices.Contains(measured, measureOf(goal)) {
		return problem("goal", ProblemKind, goal.Name)
	}
	if goal.Archived {
		return problem("goal", ProblemFinished, goal.Name)
	}
	return nil
}

func (s service) SetPlan(ctx context.Context, goalID string, monthly *money.Money) (kernel.Receipt, error) {
	return s.change(ctx, "goals.set-plan", goalID, func(_ *kernel.Tx, goal domain.Goal) (domain.Goal, error) {
		if err := open(goal, Money); err != nil {
			return goal, err
		}
		if err := notOfABill(goal); err != nil {
			return goal, err
		}
		if monthly == nil {
			goal.MonthlyContribution = money.Money{}
			return goal, nil
		}
		if !monthly.IsPositive() {
			return goal, problem("monthly", ProblemMonthly)
		}
		if monthly.ExceedsMax() {
			return goal, problem("monthly", ProblemTooLarge)
		}
		if monthly.Currency != goalCurrency(goal) {
			return goal, problem("monthly", ProblemCurrency)
		}
		goal.MonthlyContribution = *monthly
		return goal, nil
	})
}

func (s service) SetDay(ctx context.Context, goalID string, day time.Time) (kernel.Receipt, error) {
	return s.change(ctx, "goals.set-day", goalID, func(tx *kernel.Tx, goal domain.Goal) (domain.Goal, error) {
		if err := open(goal); err != nil {
			return goal, err
		}
		if err := notOfABill(goal); err != nil {
			return goal, err
		}
		if !day.IsZero() {
			if day = dateutil.CalendarDayUTC(day); day.Before(tx.Today()) {
				return goal, problem("day", ProblemPast)
			}
			if err := kernel.CheckDay("day", day); err != nil {
				return goal, err
			}
		}
		goal.TargetDate = day
		return goal, nil
	})
}

func (s service) Pause(ctx context.Context, goalID string, until time.Time) (kernel.Receipt, error) {
	return s.change(ctx, "goals.pause", goalID, func(tx *kernel.Tx, goal domain.Goal) (domain.Goal, error) {
		if err := open(goal); err != nil {
			return goal, err
		}
		if until = dateutil.CalendarDayUTC(until); !until.After(tx.Today()) {
			return goal, problem("until", ProblemPause)
		}
		if err := kernel.CheckDay("until", until); err != nil {
			return goal, err
		}
		return goal.WaitUntil(tx.Today(), until), nil
	})
}

func (s service) Resume(ctx context.Context, goalID string) (kernel.Receipt, error) {
	return s.change(ctx, "goals.resume", goalID, func(tx *kernel.Tx, goal domain.Goal) (domain.Goal, error) {
		if goal.PausedUntil.IsZero() {
			return goal, nil
		}
		return goal.StopWaiting(tx.Today()), nil
	})
}

func (s service) Finish(ctx context.Context, goalID string) (Freed, error) {
	var out Freed
	receipt, err := s.change(ctx, "goals.finish", goalID, func(tx *kernel.Tx, goal domain.Goal) (domain.Goal, error) {
		var err error
		if out.Amount, err = freed(tx, goal); err != nil {
			return goal, err
		}
		goal = release(goal, tx)
		if goal.Archived {
			return goal, nil // older versions put goals away and kept their money (#592)
		}
		if goal, err = keepsPaid(tx, goal); err != nil {
			return goal, err
		}
		goal = goal.StopWaiting(tx.Today())
		goal.Archived, goal.FinishedOn = true, tx.Today()
		return goal, nil
	})
	if err != nil {
		return Freed{}, err
	}
	out.Receipt = receipt
	return out, nil
}

// freed is what becomes free when a goal gives up what is set aside for it, or nil.
func freed(r kernel.Reader, goal domain.Goal) (*kernel.Total, error) {
	to, err := kernel.NewSummer(r)
	if err != nil {
		return nil, err
	}
	any := false
	for _, a := range goal.Allocations {
		if !a.Amount.IsPositive() {
			continue
		}
		any = true
		if err := to.Add(a.Amount); err != nil {
			return nil, err
		}
	}
	if !any {
		return nil, nil
	}
	return ptr(to.Total()), nil
}

func (s service) Reopen(ctx context.Context, goalID string) (kernel.Receipt, error) {
	return s.change(ctx, "goals.reopen", goalID, func(_ *kernel.Tx, goal domain.Goal) (domain.Goal, error) {
		goal.Archived, goal.FinishedOn = false, time.Time{}
		return goal, nil
	})
}

func (s service) SetDone(ctx context.Context, goalID string, done bool) (kernel.Receipt, error) {
	return s.change(ctx, "goals.set-done", goalID, func(tx *kernel.Tx, goal domain.Goal) (domain.Goal, error) {
		if err := open(goal, Once); err != nil || goal.IsMilestoneDone() == done {
			return goal, err
		}
		goal.DoneAt = time.Time{}
		if done {
			goal.DoneAt = tx.Now()
		}
		return goal, nil
	})
}

func (s service) CheckIn(ctx context.Context, goalID string) (kernel.Receipt, error) {
	return s.change(ctx, "goals.check-in", goalID, func(tx *kernel.Tx, goal domain.Goal) (domain.Goal, error) {
		if err := open(goal, Checks); err != nil {
			return goal, err
		}
		if slices.ContainsFunc(goal.CheckIns, func(at time.Time) bool { return dateutil.CalendarDayUTC(at).Equal(tx.Today()) }) {
			return goal, nil
		}
		goal.CheckIns = append(slices.Clone(goal.CheckIns), tx.Now())
		return goal, nil
	})
}

func (s service) SetOrder(ctx context.Context, goalIDs []string) (kernel.Receipt, error) {
	return s.do(ctx, "goals.set-order", func(tx *kernel.Tx) error {
		all, err := goalbook.All(tx, tx.Today())
		if err != nil {
			return err
		}
		for _, id := range goalIDs {
			if !slices.ContainsFunc(all, func(g domain.Goal) bool { return g.ID == id }) {
				_, err := goalbook.Require(tx, id, tx.Today()) // somebody removed it while the page was open
				return err
			}
		}
		return number(tx, inOrder(goalplan.Ordered(all), goalIDs))
	})
}

// inOrder puts named goals first, in the order of their names. The others follow as they were.
func inOrder(all []domain.Goal, ids []string) []domain.Goal {
	place := map[string]int{}
	for i, id := range ids {
		if _, twice := place[id]; !twice {
			place[id] = i
		}
	}
	at := func(g domain.Goal) int {
		if i, named := place[g.ID]; named {
			return i
		}
		return len(ids)
	}
	out := slices.Clone(all)
	slices.SortStableFunc(out, func(a, b domain.Goal) int { return at(a) - at(b) })
	return out
}

func number(tx *kernel.Tx, all []domain.Goal) error {
	for i, goal := range all {
		if goal.FundingOrder == i+1 {
			continue
		}
		goal.FundingOrder = i + 1
		if err := goalbook.Put(tx, goal); err != nil {
			return err
		}
	}
	return nil
}

// comesLast gives a new goal the last place. The others only get a number when that is the one way
// to do so: without a saved order a goal goes by its day.
func comesLast(tx *kernel.Tx, id string) error {
	all, err := goalbook.All(tx, tx.Today())
	if err != nil {
		return err
	}
	all = goalplan.Ordered(all)
	for i, goal := range all {
		if goal.ID == id {
			if i == len(all)-1 {
				return nil
			}
			all = append(slices.Delete(slices.Clone(all), i, i+1), goal)
			break
		}
	}
	return number(tx, all)
}

func (s service) Remove(ctx context.Context, goalID string) (Freed, error) {
	var out Freed
	receipt, err := s.do(ctx, "goals.remove", func(tx *kernel.Tx) error {
		goal, err := goalbook.Require(tx, goalID, tx.Today())
		if err != nil {
			return err
		}
		if err := notOfABill(goal); err != nil {
			return err
		}
		if out.Amount, err = freed(tx, goal); err != nil {
			return err
		}
		if err := Forget(tx, goalID); err != nil {
			return err
		}
		_, err = goalbook.Delete(tx, goalID)
		return err
	})
	if err != nil {
		return Freed{}, err
	}
	out.Receipt = receipt
	return out, nil
}

// gone looks after goals that go away in another way than Remove, such as one that saved for a bill.
func gone(tx *kernel.Tx) error {
	changes, err := kernel.Deltas(tx, kernel.Goals)
	if err != nil {
		return err
	}
	for _, c := range changes {
		if c.After != nil {
			continue
		}
		if err := Forget(tx, c.ID); err != nil {
			return err
		}
	}
	return nil
}

// Forget takes a goal that goes away out of every record and rule of this area that names it. Sync uses it
// too, when the other device added something for a goal that this one removed.
func Forget(tx *kernel.Tx, goalID string) error {
	transactions, err := kernel.List(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	for _, t := range transactions {
		if t.GoalID != goalID {
			continue
		}
		t.GoalID = ""
		if err := kernel.Put(tx, kernel.Transactions, t); err != nil {
			return err
		}
	}
	tasks, err := kernel.List(tx, kernel.Tasks)
	if err != nil {
		return err
	}
	for _, t := range tasks {
		if t.RelatedType != domain.RelatedGoal || t.RelatedID != goalID {
			continue
		}
		t.RelatedType, t.RelatedID = domain.RelatedNone, ""
		if err := kernel.Put(tx, kernel.Tasks, t); err != nil {
			return err
		}
	}
	budgets, err := kernelread.LiveBudgets(tx)
	if err != nil {
		return err
	}
	for _, b := range budgets {
		if b.LinkedGoalID != goalID {
			continue
		}
		b.LinkedGoalID = ""
		if b.TargetDate.IsZero() || !b.TargetAmount.IsPositive() {
			// The goal had the amount and the day, so nothing is left to reach.
			b.TargetKind, b.TargetAmount, b.TargetDate = domain.TargetNone, money.Zero(b.Limit.Currency), time.Time{}
		}
		if err := kernel.Put(tx, kernel.Budgets, b); err != nil {
			return err
		}
	}
	return nil
}
