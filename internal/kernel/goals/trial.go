// SPDX-License-Identifier: MIT

package goals

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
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
			_, err := goalbook.Require(in.r, goalID, in.Today)
			return out, err
		}
		if !g.Active() || !g.Known() || billOf(g.Goal) != "" {
			return out, nil
		}
		amounts, err := stops(g, in.Rates.TwoDecimals)
		if err != nil {
			return out, err
		}
		var plan *trialPlan
		if g.DebtID == "" {
			plan, err = in.newTrialPlan(g)
			if err != nil {
				return out, err
			}
		}
		for i, amount := range amounts {
			var stop Stop
			if plan != nil {
				stop, err = in.stopFast(g, amount, plan)
			} else {
				stop, err = in.stop(g, amount)
			}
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

// trialPlan holds unchanged savers and baseline months across all stops of a non-debt goal's trial.
type trialPlan struct {
	goalID        string
	going         []goalplan.Goal
	savers        []goalplan.Saver
	saverIdx      int
	hasSharedDebt bool
	beforePlanned time.Time
	beforeFinish  time.Time
}

func (in look) newTrialPlan(g goalplan.Goal) (*trialPlan, error) {
	going, savers, err := goalplan.Savers(in.Goals, in.Rates)
	if err != nil {
		return nil, err
	}
	tp := &trialPlan{
		goalID:        g.ID,
		going:         going,
		savers:        savers,
		saverIdx:      slices.IndexFunc(going, func(o goalplan.Goal) bool { return o.ID == g.ID }),
		hasSharedDebt: slices.ContainsFunc(savers, func(s goalplan.Saver) bool { return len(s.With) > 0 }),
	}
	if tp.beforePlanned, err = in.planned(g); err != nil {
		return nil, err
	}
	if tp.beforeFinish, err = in.finish(g); err != nil {
		return nil, err
	}
	return tp, nil
}

func (in look) stopFast(g goalplan.Goal, amount int64, tp *trialPlan) (Stop, error) {
	out := Stop{Monthly: money.New(amount, g.TargetAmount.Currency)}
	if amount == 0 {
		return in.stopZeroFast(g, out, tp)
	}
	if g.Part != nil && amount == g.Part.Amount {
		out.Ends = endsOf(in.ways)
		goal, _ := in.saved(g.ID)
		var err error
		out.Outcome, err = in.compare(in, goal)
		return out, err
	}
	book, ok, err := in.Book.WithContribution(g.ID, out.Monthly)
	if err != nil {
		return out, err
	}
	if !ok {
		return in.stop(g, amount)
	}
	after, updated, updatedSaver, ready, err := in.applyFast(book, g.ID, tp)
	if err != nil {
		return out, err
	}
	if !ready {
		goal, _ := in.saved(g.ID)
		goal.MonthlyContribution = out.Monthly
		out.Ends = endsOf(after.ways)
		out.Outcome, err = in.compare(after, goal)
		return out, err
	}
	out.Ends = endsOf(after.ways)
	out.Outcome, err = in.compareFast(after, updated, updatedSaver, tp)
	return out, err
}

func (in look) stopZeroFast(g goalplan.Goal, out Stop, tp *trialPlan) (Stop, error) {
	out.Outcome = Outcome{Kind: Never}
	if tp.saverIdx >= 0 && !tp.hasSharedDebt {
		going := slices.Delete(slices.Clone(tp.going), tp.saverIdx, tp.saverIdx+1)
		savers := slices.Delete(slices.Clone(tp.savers), tp.saverIdx, tp.saverIdx+1)
		paths, err := goalplan.Paths(savers, in.Sharing(going))
		if err != nil {
			return out, err
		}
		out.Ends = make(map[string]time.Time, len(paths))
		start := dateutil.MonthStart(in.Today)
		for i, balances := range paths {
			if balances != nil {
				out.Ends[going[i].ID] = path{from: start, balances: balances, reached: true}.month()
			}
		}
		return out, nil
	}
	var err error
	out.Ends, err = in.finishes(slices.DeleteFunc(slices.Clone(in.Goals), func(o goalplan.Goal) bool { return o.ID == g.ID }))
	return out, err
}

func (in look) applyFast(book saving.Book, goalID string, tp *trialPlan) (look, goalplan.Goal, goalplan.Saver, bool, error) {
	after := in
	after.Book = book
	var err error
	if after.gets, after.judged, err = after.Shares(); err != nil {
		return after, goalplan.Goal{}, goalplan.Saver{}, false, err
	}
	if after.next, _, err = after.NextShares(); err != nil {
		return after, goalplan.Goal{}, goalplan.Saver{}, false, err
	}
	updated, _ := after.Goal(goalID)
	updatedSaver, err := updated.Saver(updated.Takes())
	if err != nil {
		return after, updated, updatedSaver, false, err
	}
	if tp.saverIdx < 0 && updated.Active() && updated.Known() && (updated.Part != nil || updated.DebtID != "") {
		after, err = after.shared()
		return after, updated, updatedSaver, false, err
	}
	going, savers := tp.going, tp.savers
	if tp.saverIdx >= 0 {
		going = slices.Clone(tp.going)
		going[tp.saverIdx] = updated
		savers = slices.Clone(tp.savers)
		savers[tp.saverIdx] = updatedSaver
	}
	paths, err := goalplan.Paths(savers, after.Sharing(going))
	if err != nil {
		return after, updated, updatedSaver, false, err
	}
	start := dateutil.MonthStart(after.Today)
	after.ways = make(map[string]path, len(paths))
	for i, balances := range paths {
		if balances != nil {
			after.ways[going[i].ID] = path{from: start, balances: balances, reached: true}
		}
	}
	return after, updated, updatedSaver, true, nil
}

func endsOf(ways map[string]path) map[string]time.Time {
	out := make(map[string]time.Time, len(ways))
	for id, way := range ways {
		out[id] = way.month()
	}
	return out
}

func (in look) compareFast(after look, g goalplan.Goal, saver goalplan.Saver, tp *trialPlan) (Outcome, error) {
	if !g.Known() || g.Archived || g.Reached() || !g.Goes() {
		return Outcome{}, nil
	}
	out := Outcome{}
	if !g.TargetDate.IsZero() {
		out.Monthly, out.Flat = g.ByDay, g.Flat
	}
	if after.judged && g.Active() && g.Part != nil {
		if over := g.Asks().Amount - after.gets[g.ID].Amount; over > 0 {
			out.TooMuch = ptr(money.New(over, g.Part.Currency))
		}
	}
	if g.Active() && out.TooMuch == nil {
		out.Before = tp.beforeFinish
		p, err := after.going(g)
		if err != nil {
			return out, err
		}
		out.Finish = p.month()
	} else {
		out.Before = tp.beforePlanned
		balances, reached, err := goalplan.Path(saver)
		if err != nil {
			return out, err
		}
		out.Finish = path{from: g.StartsOn(after.Today), balances: balances, reached: reached}.month()
	}
	switch months := dateutil.MonthsBetween(out.Before, out.Finish); {
	case out.Finish.IsZero():
		out.Kind = Never
	case out.Before.IsZero():
		out.Kind = ReachedIn
	case months < 0:
		out.Kind, out.Months = Sooner, -months
	case months > 0:
		out.Kind, out.Months = Later, months
	default:
		out.Kind = Same
	}
	return out, nil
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
func stops(g goalplan.Goal, in currency.Units) ([]int64, error) {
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
	step := money.RoundStep(top, in.Whole(g.TargetAmount.Currency), mostSteps)
	for n := int64(1); n <= top/step; n++ {
		amounts = append(amounts, n*step)
	}
	if last := top / step * step; last < top { // up to the next round amount, or all it lacks
		amounts = append(amounts, last+min(step, lacks-last))
	}
	slices.Sort(amounts)
	return slices.Compact(amounts), nil
}

// rowStops computes the slider stops, current stop index, and baseline outcome for one active goal
// row without simulating any other monthly amounts.
func (in look) rowStops(g goalplan.Goal, finish time.Time) ([]money.Money, int, Outcome, error) {
	amounts, err := stops(g, in.Rates.TwoDecimals)
	if err != nil {
		return nil, 0, Outcome{}, err
	}
	out := make([]money.Money, len(amounts))
	now := 0
	for i, amount := range amounts {
		out[i] = money.New(amount, g.TargetAmount.Currency)
		if g.Part != nil && amount == g.Part.Amount {
			now = i
		}
	}
	if g.Part == nil {
		if g.Bills.IsPositive() {
			return out, now, Outcome{}, nil
		}
		return out, now, Outcome{Kind: Never}, nil
	}
	outcome, err := in.nowOutcome(g, finish)
	return out, now, outcome, err
}

// nowOutcome computes the Outcome of today's monthly amount (matching in.compare(in, goal))
// using the row's already-computed Finish when the goal is not short of free money.
func (in look) nowOutcome(g goalplan.Goal, finish time.Time) (Outcome, error) {
	if !g.Known() || g.Archived || g.Reached() || !g.Goes() {
		return Outcome{}, nil
	}
	out := Outcome{}
	if !g.TargetDate.IsZero() {
		out.Monthly, out.Flat = g.ByDay, g.Flat
	}
	if in.judged && g.Active() && g.Part != nil {
		if over := g.Asks().Amount - in.gets[g.ID].Amount; over > 0 {
			out.TooMuch = ptr(money.New(over, g.Part.Currency))
		}
	}
	if g.Active() && out.TooMuch == nil {
		out.Before, out.Finish = finish, finish
	} else {
		planned, err := in.planned(g)
		if err != nil {
			return out, err
		}
		out.Before, out.Finish = planned, planned
	}
	if out.Finish.IsZero() {
		out.Kind = Never
	} else {
		out.Kind = Same
	}
	return out, nil
}
