// SPDX-License-Identifier: MIT

package saving

import (
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Standing is where a goal stands today: the one definition shared by Goals, Home and Notifications.
type Standing string

const (
	StandingFinished Standing = "finished"
	StandingUnknown  Standing = "unknown"
	StandingReached  Standing = "reached"
	StandingPaused   Standing = "paused"
	StandingLate     Standing = "late"
	StandingBehind   Standing = "behind"
	StandingNoDay    Standing = "noDay"
	StandingOnTrack  Standing = "track"
)

// Pace says whether a goal counts among those that can be on track, and whether it is. A paused goal is
// neither on track nor behind, one that lacks an exchange rate cannot be judged, and a finished one is over.
func (s Standing) Pace() (counts, onTrack bool) {
	switch s {
	case StandingReached, StandingNoDay, StandingOnTrack:
		return true, true
	case StandingLate, StandingBehind:
		return true, false
	}
	return false, false
}

// GoalStatus is where one goal stands and how much of it there is, as the Goals page says it.
type GoalStatus struct {
	Goal     domain.Goal
	Plan     goalplan.Goal
	Standing Standing
	// Attained is how much of it there is, also when it was archived later.
	goals.Attained
	Target money.Money
}

// GoalStatuses evaluates every goal in the book with the same pace, standing, reached, percent and
// missing-currency rules as the Goals page.
func (b Book) GoalStatuses(tasks []domain.Task) ([]GoalStatus, error) {
	gets, judged, err := b.Shares()
	if err != nil {
		return nil, err
	}
	next, _, err := b.NextShares()
	if err != nil {
		return nil, err
	}
	linked := goals.BuildTaskIndex(tasks)
	out := make([]GoalStatus, 0, len(b.All))
	for _, goal := range b.All {
		standing, err := b.StandingOf(goal, tasks, gets, next, judged)
		if err != nil {
			return nil, err
		}
		st := GoalStatus{Goal: goal, Standing: standing}
		plan := goalplan.Goal{Goal: goal}
		if goal.IsFinancial() {
			plan, _ = b.Goal(goal.ID)
			st.Plan, st.Target = plan, goal.TargetAmount
		}
		if st.Attained, err = goals.AttainedOf(plan, linked[goal.ID], b.Today); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, nil
}

// StandingOf returns where a single goal stands today given the household's monthly shares.
func (b Book) StandingOf(goal domain.Goal, tasks []domain.Task, gets, next map[string]money.Money, judged bool) (Standing, error) {
	if goal.Archived {
		return StandingFinished, nil
	}
	if !goal.IsFinancial() {
		switch progress := goals.EvaluateProgress(goal, tasks, b.Today); {
		case progress.Complete:
			return StandingReached, nil
		case !goal.PausedUntil.IsZero() && dateutil.CalendarDayUTC(goal.PausedUntil).After(b.Today):
			return StandingPaused, nil
		case b.goalLate(goal):
			return StandingLate, nil
		}
		return onGoalDay(goal), nil
	}
	g, _ := b.Goal(goal.ID)
	switch {
	case !g.Known():
		return StandingUnknown, nil
	case g.Reached():
		return StandingReached, nil
	case g.Paused:
		return StandingPaused, nil
	case b.goalLate(goal):
		return StandingLate, nil
	}
	behind, err := b.GoalBehind(g, gets, next, judged)
	if err != nil {
		return "", err
	}
	if behind {
		return StandingBehind, nil
	}
	return onGoalDay(goal), nil
}

// GoalBehind reports whether what is left in a month does not reach the part of an active goal, now or in
// the months after this one, or whether the part a person set does not reach the target by its day.
func (b Book) GoalBehind(g goalplan.Goal, gets, next map[string]money.Money, judged bool) (bool, error) {
	if g.Part == nil {
		return false, nil
	}
	if b.shortOf(g, gets, judged) || b.shortLaterOf(g, next, judged) || b.spentLastOf(g) {
		return true, nil
	}
	if g.ByDay == nil || g.Asks().Amount >= g.Own(*g.ByDay).Amount {
		return false, nil
	}
	saver, err := g.Saver(g.Part.Amount)
	if err != nil {
		return false, err
	}
	balances, reached, err := goalplan.Path(saver)
	if err != nil {
		return false, err
	}
	return reached && int64(len(balances)) > goalplan.MonthsLeft(b.Today, g.TargetDate) || !reached, nil
}

func (b Book) goalLate(goal domain.Goal) bool {
	return !goal.TargetDate.IsZero() && dateutil.CalendarDayUTC(goal.TargetDate).Before(b.Today)
}

func (b Book) shortOf(g goalplan.Goal, gets map[string]money.Money, judged bool) bool {
	return judged && g.Active() && g.Part != nil && gets[g.ID].Amount < g.Asks().Amount
}

func (b Book) shortLaterOf(g goalplan.Goal, next map[string]money.Money, judged bool) bool {
	return judged && g.Active() && g.Part != nil && next[g.ID].Amount < g.Next().Amount
}

func (b Book) spentLastOf(g goalplan.Goal) bool {
	return g.Later != nil && g.Later.IsPositive() && goalplan.MonthsLeft(b.Today, g.TargetDate) <= 1
}

func onGoalDay(goal domain.Goal) Standing {
	if goal.TargetDate.IsZero() {
		return StandingNoDay
	}
	return StandingOnTrack
}
