// SPDX-License-Identifier: MIT

package goals

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// mostSteps is how many round steps a trial has. Nothing, today's part and all that is missing can
// come on top.
const mostSteps = 50

func (s service) Trial(ctx context.Context, goalID string) (Trial, error) {
	return ask(ctx, s, func(in look) (Trial, error) {
		out := Trial{GoalID: goalID}
		g, ok := in.Goal(goalID)
		if !ok {
			_, err := kernel.Require(in.r, kernel.Goals, goalID)
			return out, err
		}
		if !g.Active() || !g.Known() || billOf(g.Goal) != "" {
			return out, nil
		}
		amounts, err := stops(g)
		if err != nil {
			return out, err
		}
		for i, amount := range amounts {
			stop, err := in.stop(g, amount)
			if err != nil {
				return out, err
			}
			stop.Moved = in.moved(g.ID, stop.Ends)
			if g.Part != nil && amount == g.Part.Amount {
				out.Now = i
			}
			out.Stops = append(out.Stops, stop)
		}
		return out, nil
	})
}

// stop tries one amount a month.
func (in look) stop(g goalplan.Goal, amount int64) (Stop, error) {
	out := Stop{Monthly: money.New(amount, g.TargetAmount.Currency)}
	goal, _ := in.saved(g.ID)
	switch {
	case amount == 0 && g.Bills.IsPositive():
		// The bills go on paying the debt. The least amount is less than they bring, and asks for nothing.
		goal.MonthlyContribution = money.New(1, g.TargetAmount.Currency)
	case amount == 0:
		// No amount of its own would mean what the day asks for, so the goal stands aside instead.
		out.Outcome = Outcome{Kind: Never}
		var err error
		out.Ends, err = in.finishes(slices.DeleteFunc(slices.Clone(in.Goals), func(o goalplan.Goal) bool { return o.ID == g.ID }))
		return out, err
	case g.Part == nil || amount != g.Part.Amount:
		// With today's part it goes on as it does now, also when it asks for more from the next month.
		goal.MonthlyContribution = out.Monthly
	}
	after, err := in.with(goal)
	if err != nil {
		return out, err
	}
	out.Ends = make(map[string]time.Time, len(after.ways))
	for id, way := range after.ways {
		out.Ends[id] = way.month()
	}
	out.Outcome, err = in.compare(after, goal)
	return out, err
}

// moved lists the active goals but one whose end is another one.
func (in look) moved(but string, ends map[string]time.Time) []Moved {
	var out []Moved
	for _, g := range in.Goals {
		was, finish := in.ways[g.ID].month(), ends[g.ID]
		if g.ID != but && g.Active() && !finish.Equal(was) {
			out = append(out, Moved{GoalID: g.ID, Goal: g.Name, Was: was, Finish: finish})
		}
	}
	return out
}

// stops returns the amounts to try, from nothing to twice what an active goal needs each month, and
// never more than it lacks. A goal that asks for nothing is taken to need a year.
func stops(g goalplan.Goal) ([]int64, error) {
	lacks := g.ToGo.Amount
	need, err := money.CeilDiv(lacks, 12)
	if err != nil {
		return nil, err
	}
	amounts := []int64{0}
	if g.Part != nil {
		need = max(g.Part.Amount, cmp.Or(g.ByDay, g.Part).Amount)
		amounts = append(amounts, g.Part.Amount)
	}
	top := lacks
	if need <= lacks/2 {
		top = 2 * need
	}
	one := int64(1)
	for range currency.Decimals(g.TargetAmount.Currency) {
		one *= 10
	}
	step := money.RoundStep(top, one, mostSteps)
	for n := int64(1); n <= top/step; n++ {
		amounts = append(amounts, n*step)
	}
	if last := top / step * step; last < top { // up to the next round amount, or all it lacks
		amounts = append(amounts, last+min(step, lacks-last))
	}
	slices.Sort(amounts)
	return slices.Compact(amounts), nil
}
