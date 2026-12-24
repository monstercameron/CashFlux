// SPDX-License-Identifier: MIT

package goals

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/smoothing"
)

// look is everything the pages of the area are made from, as it stands at one moment.
type look struct {
	saving.Book
	r       kernel.Reader
	canEdit bool
	tasks   []domain.Task
	// gets is what each active goal gets of what is left in a month. judged is false without a usual
	// month: nothing is behind then.
	gets   map[string]money.Money
	judged bool
	// next is what each gets in the months after this one.
	next map[string]money.Money
	// ways is how the active goals go on when they share what is left in a month, by goal. It is the
	// one answer to when a goal is reached.
	ways     map[string]path
	onCourse func(goalID string)
}

func (s service) read(r kernel.Reader) (look, error) {
	in := look{r: r, canEdit: s.k.Allows(kernel.EditRecords)}
	var err error
	if in.Book, err = saving.Read(r, s.k.Now()); err != nil {
		return in, err
	}
	if in.tasks, err = kernel.List(r, kernel.Tasks); err != nil {
		return in, err
	}
	return in.shared()
}

// shared returns the look with what the active goals get of what is left in a month.
func (in look) shared() (look, error) {
	var err error
	if in.gets, in.judged, err = in.Shares(); err != nil {
		return in, err
	}
	if in.next, _, err = in.NextShares(); err != nil {
		return in, err
	}
	in.ways, err = in.together(in.Goals)
	return in, err
}

// ask answers a question about what is there now.
func ask[T any](ctx context.Context, s service, answer func(look) (T, error)) (T, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (T, error) {
		in, err := s.read(r)
		if err != nil {
			var none T
			return none, err
		}
		return answer(in)
	})
}

// with returns the look as it would be with one goal changed or added.
func (in look) with(goal domain.Goal) (look, error) {
	all := slices.Clone(in.All)
	if i := slices.IndexFunc(all, func(g domain.Goal) bool { return g.ID == goal.ID }); i >= 0 {
		all[i] = goal
	} else {
		all = append(all, goal)
	}
	var err error
	if in.Book, err = in.Book.With(all); err != nil {
		return in, err
	}
	return in.shared()
}

var measures = map[domain.GoalKind]Measure{domain.GoalKindFinancial: Money, domain.GoalKindChecklist: Steps,
	domain.GoalKindMilestone: Once, domain.GoalKindHabit: Checks}

func measureOf(goal domain.Goal) Measure { return measures[goal.EffectiveKind()] }

// billOf returns the recurring payment that made a goal.
func billOf(goal domain.Goal) string { return smoothing.SmoothingRecurringID(goal) }

func shared(goal domain.Goal) bool {
	return goal.OwnerID == "" || goal.OwnerID == domain.GroupOwnerID
}

// shows reports whether a goal is in a view, finished or not.
func (v View) shows(goal domain.Goal) bool {
	switch {
	case v.MemberID == Household && !shared(goal):
		return false
	case v.MemberID != "" && v.MemberID != Household && goal.OwnerID != v.MemberID:
		return false
	}
	return v.AccountID == "" || slices.ContainsFunc(goal.Allocations, func(a domain.GoalAllocation) bool {
		return a.AccountID == v.AccountID && a.Amount.IsPositive()
	})
}

// late reports whether the day of a goal was before today.
func (in look) late(goal domain.Goal) bool {
	return !goal.TargetDate.IsZero() && dateutil.CalendarDayUTC(goal.TargetDate).Before(in.Today)
}

// standing is the one definition of where a goal stands.
func (in look) standing(goal domain.Goal) (Standing, error) {
	if goal.Archived {
		return Finished, nil
	}
	if !goal.IsFinancial() {
		switch progress := goals.EvaluateProgress(goal, in.tasks, in.Today); {
		case progress.Complete:
			return Reached, nil
		case !goal.PausedUntil.IsZero() && dateutil.CalendarDayUTC(goal.PausedUntil).After(in.Today):
			return Paused, nil
		case in.late(goal):
			return Late, nil
		}
		return onDay(goal), nil
	}
	g, _ := in.Goal(goal.ID)
	switch {
	case !g.Known():
		return Unknown, nil
	case g.Reached():
		return Reached, nil
	case g.Paused:
		return Paused, nil
	case in.late(goal):
		return Late, nil
	}
	behind, err := in.behind(g)
	if err != nil {
		return "", err
	}
	if behind {
		return Behind, nil
	}
	return onDay(goal), nil
}

func onDay(goal domain.Goal) Standing {
	if goal.TargetDate.IsZero() {
		return NoDay
	}
	return OnTrack
}

// behind reports whether what is left in a month does not reach the part of an active goal, now or in
// the months after this one, or whether the part a person set does not reach the target by its day.
func (in look) behind(g goalplan.Goal) (bool, error) {
	if g.Part == nil {
		return false, nil
	}
	if in.short(g.ID) || in.shortLater(g) || in.spentLast(g) {
		return true, nil
	}
	if g.ByDay == nil || g.Asks().Amount >= g.Own(*g.ByDay).Amount {
		return false, nil
	}
	path, err := in.pathOf(g, g.Part.Amount)
	return path.reached && int64(len(path.balances)) > goalplan.MonthsLeft(in.Today, g.TargetDate) || !path.reached, err
}

// shortLater reports whether what is left in the months after this one does not reach what an active goal
// asks for then.
func (in look) shortLater(g goalplan.Goal) bool {
	return in.judged && g.Active() && g.Part != nil && in.next[g.ID].Amount < g.Next().Amount
}

// spentLast reports whether money was spent from a goal in the month of its day. No later month before
// that day can bring it back.
func (in look) spentLast(g goalplan.Goal) bool {
	return g.Later != nil && g.Later.IsPositive() && goalplan.MonthsLeft(in.Today, g.TargetDate) <= 1
}

// needs is what a goal that is behind has to get each month: its part, or what its day asks for when
// that is more, and of both what the bills for its debt leave. gets is what it gets: what is left for it, and no more than its part. When this month's
// part is there, both are about the months after it.
func (in look) needs(g goalplan.Goal) (needs, gets money.Money) {
	needs = *g.Asks()
	gets = needs
	if g.ByDay != nil {
		needs.Amount = max(needs.Amount, g.Own(*g.ByDay).Amount)
	}
	if in.judged {
		gets = in.gets[g.ID]
	}
	switch {
	case in.spentLast(g): // only this month is left to bring what is missing
		needs, gets.Amount = g.ToGo, min(gets.Amount, g.Needs.Amount)
	case gets.Amount < needs.Amount:
	case in.shortLater(g):
		needs, gets = *g.Next(), in.next[g.ID]
	}
	return needs, gets
}

// path is how a goal goes on from the first day of a month.
type path struct {
	from     time.Time
	balances []int64
	reached  bool
}

func (in look) pathOf(g goalplan.Goal, monthly int64) (path, error) {
	saver, err := g.Saver(monthly)
	if err != nil {
		return path{}, err
	}
	out := path{from: g.StartsOn(in.Today)}
	out.balances, out.reached, err = goalplan.Path(saver)
	return out, err
}

// month is the first day of the month in which the target is reached, or zero.
func (p path) month() time.Time {
	if !p.reached {
		return time.Time{}
	}
	return dateutil.AddMonths(p.from, len(p.balances)-1)
}

func monthEnd(day time.Time) time.Time { return dateutil.MonthStart(day).AddDate(0, 1, -1) }

// going is the path of a goal with what it gets each month. An active one shares what is left with
// the others, a paused one gets its part. It has no balances when the target is never reached.
func (in look) going(g goalplan.Goal) (path, error) {
	switch {
	case g.Active():
		return in.ways[g.ID], nil
	case !g.Goes() || !g.Known() || g.Reached() || g.Archived:
		return path{}, nil
	}
	if in.onCourse != nil {
		in.onCourse(g.ID)
	}
	return in.pathOf(g, g.Takes())
}

// sum adds up amounts in the household's currency.
func (in look) sum(amounts ...money.Money) (kernel.Total, error) {
	to, err := kernel.NewSummer(in.r)
	if err != nil {
		return kernel.Total{}, err
	}
	for _, amount := range amounts {
		if err := to.Add(amount); err != nil {
			return kernel.Total{}, err
		}
	}
	return to.Total(), nil
}

// lacks names currencies that a total leaves out because a goal could not be worked out.
func lacks(total kernel.Total, unknown []goalplan.Goal) kernel.Total {
	for _, g := range unknown {
		total.Missing = append(total.Missing, g.Missing...)
	}
	slices.Sort(total.Missing)
	total.Missing = slices.Compact(total.Missing)
	return total
}

func (in look) accountName(id string) string {
	a, _ := in.Account(id)
	return a.Name
}

func byName(list []Choice) []Choice {
	slices.SortFunc(list, func(a, b Choice) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) })
	return list
}

func ptr[T any](v T) *T { return &v }
