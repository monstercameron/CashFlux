// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
)

func (e *example) Choices(context.Context) (goals.Choices, error) {
	members, categories := exampleNames()
	out := goals.Choices{Today: exampleToday, Currency: "USD", Currencies: []string{"USD", "EUR"}, Members: members, Categories: categories, Accounts: e.accountNames()}
	out.Ideas = []goals.Idea{
		{Kind: goals.IdeaEmergency}, {Kind: goals.IdeaTrip, Day: exampleDay(2027, 6, 30)}, {Kind: goals.IdeaBill, Day: exampleDay(2027, 12, 31)},
		{Kind: goals.IdeaCar, Day: exampleDay(2028, 12, 31)}, {Kind: goals.IdeaRepairs, CategoryID: "repairs"}, {Kind: goals.IdeaWedding, Day: exampleDay(2028, 6, 30)},
		{Kind: goals.IdeaBaby, Day: exampleDay(2027, 9, 30)}, {Kind: goals.IdeaHome, Day: exampleDay(2029, 12, 31)}, {Kind: goals.IdeaMoving, Day: exampleDay(2027, 6, 30)},
	}
	return out, nil
}

func (e *example) accountNames() (out []goals.Choice) {
	for _, a := range e.accounts {
		out = append(out, goals.Choice{ID: a.id, Name: a.name})
	}
	return out
}

func (e *example) Outcome(_ context.Context, ask goals.OutcomeAsk) (goals.Outcome, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if d := ask.Draft; d != nil {
		return e.draftOutcome(*d), nil
	}
	g, err := e.goal(ask.GoalID)
	if err != nil {
		return goals.Outcome{}, err
	}
	have, _ := e.has(g)
	left := amountOf(g.Target.Amount-have, g.Currency)
	now, _ := e.part(g)
	out := goals.Outcome{Kind: goals.ReachedIn, Before: finishIn(left, now, exampleToday)}
	switch {
	case !ask.PausedUntil.IsZero():
		out.Finish = finishIn(left, now, ask.PausedUntil)
	case ask.Monthly == nil:
		return goals.Outcome{}, nil
	case ask.ToSave && !ask.Monthly.IsPositive():
		return goals.Outcome{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "amount", Code: goals.ProblemMonthly}}}
	case !ask.Monthly.IsPositive():
		return goals.Outcome{Kind: goals.Never}, nil
	default:
		out.Finish = finishIn(left, ask.Monthly.Amount, exampleToday)
		if over := ask.Monthly.Amount - 60_000; over > 0 {
			out.TooMuch = amountOf(over, g.Currency)
		}
	}
	if out.Before.IsZero() {
		return out, nil
	}
	months := (out.Finish.Year()-out.Before.Year())*12 + int(out.Finish.Month()-out.Before.Month())
	switch out.Kind = goals.Same; {
	case months < 0:
		out.Kind, out.Months = goals.Sooner, -months
	case months > 0:
		out.Kind, out.Months = goals.Later, months
	}
	return out, nil
}

func (e *example) draftOutcome(d goals.Draft) (out goals.Outcome) {
	if d.Idea == goals.IdeaEmergency && d.Currency == "USD" {
		out.Basics = &goals.Basics{Month: *usd(340_000), Three: *usd(1_020_000), Six: *usd(2_040_000)}
	}
	if d.Measure == goals.Money && d.Target != nil && !d.Day.IsZero() && monthsUntil(d.Day) > 0 {
		months := int64(monthsUntil(d.Day))
		out.Monthly = amountOf((d.Target.Amount+months-1)/months, d.Currency)
	}
	return out
}

func (e *example) check(d goals.Draft) error {
	var problems kernel.Problems
	if d.Name == "" {
		problems.Add("name", goals.ProblemName)
	}
	if d.Measure == goals.Money && (d.Target == nil || !d.Target.IsPositive()) {
		problems.Add("target", goals.ProblemTarget)
	}
	if d.Measure == goals.Checks && d.Count == nil {
		problems.Add("count", goals.ProblemCount)
	}
	return problems.Err()
}

func (e *example) Add(_ context.Context, d goals.Draft) (kernel.Receipt, error) {
	if err := e.check(d); err != nil {
		return kernel.Receipt{}, err
	}
	e.mu.Lock()
	e.goals = append(e.goals, &exampleGoal{Draft: d})
	e.mu.Unlock()
	return e.change(d.ID, func(*exampleGoal) error { return nil })
}

func (e *example) Edit(_ context.Context, edit goals.Edit) (kernel.Receipt, error) {
	if err := e.check(edit.Draft); err != nil {
		return kernel.Receipt{}, err
	}
	return e.change(edit.ID, func(g *exampleGoal) error { g.Draft = edit.Draft; return nil })
}

// put away frees the money of a goal.
func (e *example) freeAll(id string, then func(*exampleGoal)) (goals.Freed, error) {
	var out goals.Freed
	_, err := e.change(id, func(g *exampleGoal) error {
		loose := g.held[""]
		delete(g.held, "")
		if have, _ := e.has(g); have > 0 {
			out.Amount = &kernel.Total{Amount: *amountOf(have, g.Currency)}
		}
		g.held = map[string]int64{"": loose}
		then(g)
		return nil
	})
	return out, err
}

func (e *example) Remove(_ context.Context, id string) (goals.Freed, error) {
	return e.freeAll(id, func(gone *exampleGoal) {
		e.goals = slices.DeleteFunc(e.goals, func(g *exampleGoal) bool { return g == gone })
	})
}

func (e *example) Finish(_ context.Context, id string) (goals.Freed, error) {
	return e.freeAll(id, func(g *exampleGoal) { g.finished = exampleToday })
}

func (e *example) Reopen(_ context.Context, id string) (kernel.Receipt, error) {
	return e.change(id, func(g *exampleGoal) error { g.finished = time.Time{}; return nil })
}

func (e *example) SetPlan(_ context.Context, id string, monthly *money.Money) (kernel.Receipt, error) {
	return e.change(id, func(g *exampleGoal) error { g.Monthly = monthly; return nil })
}

func (e *example) SetDay(_ context.Context, id string, day time.Time) (kernel.Receipt, error) {
	return e.change(id, func(g *exampleGoal) error { g.Day = day; return nil })
}

func (e *example) Pause(_ context.Context, id string, until time.Time) (kernel.Receipt, error) {
	return e.change(id, func(g *exampleGoal) error {
		if !until.After(exampleToday) {
			return refuse("until", goals.ProblemPause)
		}
		g.paused = until
		return nil
	})
}

func (e *example) Resume(_ context.Context, id string) (kernel.Receipt, error) {
	return e.change(id, func(g *exampleGoal) error { g.paused = time.Time{}; return nil })
}

func (e *example) SetDone(_ context.Context, id string, done bool) (kernel.Receipt, error) {
	return e.change(id, func(g *exampleGoal) error { g.done = map[bool]int{true: 1}[done]; return nil })
}

func (e *example) CheckIn(_ context.Context, id string) (kernel.Receipt, error) {
	return e.change(id, func(g *exampleGoal) error { g.done++; g.streak++; return nil })
}

func (e *example) SetPhoto(_ context.Context, id, _ string) (kernel.Receipt, error) {
	return e.change(id, func(*exampleGoal) error { return nil })
}

func (e *example) Order(_ context.Context, ids []string) ([]goals.Ordered, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []goals.Ordered
	for place, g := range e.inOrder(ids) {
		if standing := e.standing(g); g.Measure != goals.Money || standing == goals.Reached || standing == goals.Finished || standing == goals.Paused || standing == goals.Unknown {
			continue
		}
		have, _ := e.has(g)
		row := goals.Ordered{GoalID: g.ID, Goal: g.Name, ToGo: amountOf(g.Target.Amount-have, g.Currency)}
		if monthly, _ := e.part(g); monthly > 0 {
			row.Monthly = amountOf(monthly, g.Currency)
			row.Was = finishIn(row.ToGo, monthly, exampleToday)
			row.Finish = row.Was.AddDate(0, place-slices.Index(e.goals, g), 0)
			row.Changed = !row.Finish.Equal(row.Was)
		}
		out = append(out, row)
	}
	return out, nil
}

func (e *example) inOrder(ids []string) []*exampleGoal {
	out := slices.Clone(e.goals)
	place := func(g *exampleGoal) int {
		if i := slices.Index(ids, g.ID); i >= 0 {
			return i
		}
		return len(ids)
	}
	slices.SortStableFunc(out, func(a, b *exampleGoal) int { return place(a) - place(b) })
	return out
}

func (e *example) SetOrder(_ context.Context, ids []string) (kernel.Receipt, error) {
	return e.change(ids[0], func(*exampleGoal) error { e.goals = e.inOrder(ids); return nil })
}

func (e *example) RoundUps(context.Context) (goals.RoundUps, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := goals.RoundUps{Rule: e.rule, Amount: kernel.Total{Amount: *usd(e.jar)}, Since: exampleDay(2026, 12, 1), Accounts: e.accountNames()}
	for _, g := range e.goals {
		if standing := e.standing(g); g.Measure == goals.Money && standing != goals.Reached && standing != goals.Finished {
			out.Goals = append(out.Goals, goals.Choice{ID: g.ID, Name: g.Name})
		}
	}
	return out, nil
}

func (e *example) SetRoundUps(_ context.Context, rule goals.RoundUpRule) (kernel.Receipt, error) {
	if rule.On && rule.GoalID == "" {
		return kernel.Receipt{}, refuse("goal", goals.ProblemRoundUpGoal)
	}
	return e.change("japan", func(*exampleGoal) error { e.rule = rule; return nil })
}
