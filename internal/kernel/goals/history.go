// SPDX-License-Identifier: MIT

package goals

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	mostPast   = 24
	judgedPast = 6
)

// flow is what one day did to a goal, in the currency of its place. aside marks what was set aside
// or taken out by a person.
type flow struct {
	day    time.Time
	amount money.Money
	aside  bool
}

// flows lists what is known of the past of a goal, in no order. Months that were added up are on
// their last day.
func flows(goal domain.Goal) ([]flow, error) {
	var out []flow
	for _, m := range goal.ContributionHistory {
		if day := monthOf(m); !day.IsZero() {
			out = append(out, flow{monthEnd(day), m.Amount, true})
		}
	}
	for _, c := range goal.Contributions {
		if !c.At.IsZero() {
			out = append(out, flow{dateutil.CalendarDayUTC(c.At), c.Amount, !c.Opening})
		}
	}
	for _, m := range goal.Moves {
		switch m.Kind {
		case domain.GoalMoveOut:
			neg, err := m.Amount.NegChecked()
			if err != nil {
				return nil, err
			}
			out = append(out, flow{m.Day, neg, true})
		case domain.GoalMoveSpent:
			neg, err := m.Amount.NegChecked()
			if err != nil {
				return nil, err
			}
			out = append(out, flow{m.Day, neg, false})
		case domain.GoalMoveBack:
			out = append(out, flow{m.Day, m.Amount, false})
		}
	}
	return out, nil
}

// before is what a goal had when a day began: what it has now without everything since then. It is
// never below zero, because older versions did not write down everything.
func (in look) before(g goalplan.Goal, all []flow, day time.Time) (money.Money, error) {
	var since []money.Money
	for _, f := range all {
		if !f.day.Before(day) {
			since = append(since, f.amount)
		}
	}
	moved, missing, err := goalplan.Sum(since, g.TargetAmount.Currency, in.Rates)
	if err != nil {
		return money.Money{}, err
	}
	if len(missing) > 0 {
		return g.Have, nil // a currency it has nothing left in; the line stays level there
	}
	had, err := g.Have.Sub(moved)
	if err != nil || had.IsNegative() {
		return money.Zero(g.TargetAmount.Currency), err
	}
	return had, nil
}

// past is what the goal had at the end of each month since its first entry, and has today.
func (in look) past(g goalplan.Goal) ([]DayAmount, error) {
	all, err := flows(g.Goal)
	if err != nil {
		return nil, err
	}
	var first time.Time
	for _, f := range all {
		if first.IsZero() || f.day.Before(first) {
			first = f.day
		}
	}
	now := DayAmount{Day: in.Today, Amount: g.Have}
	if first.IsZero() {
		return []DayAmount{now}, nil
	}
	this := dateutil.MonthStart(in.Today)
	month := dateutil.MonthStart(first)
	if oldest := dateutil.AddMonths(this, -mostPast); month.Before(oldest) {
		month = oldest
	}
	// Sweep month-ends newest-first, accumulating flows strictly on or after each cutoff once.
	var months []time.Time
	for ; month.Before(this); month = dateutil.AddMonths(month, 1) {
		months = append(months, month)
	}
	if len(months) == 0 {
		return []DayAmount{now}, nil
	}
	slices.SortStableFunc(all, func(a, b flow) int { return b.day.Compare(a.day) })
	out := make([]DayAmount, len(months)+1)
	out[len(months)] = now
	var since []money.Money
	pos := 0
	for i := len(months) - 1; i >= 0; i-- {
		cutoff := dateutil.AddMonths(months[i], 1)
		for pos < len(all) && !all[pos].day.Before(cutoff) {
			since = append(since, all[pos].amount)
			pos++
		}
		moved, missing, err := goalplan.Sum(since, g.TargetAmount.Currency, in.Rates)
		if err != nil {
			return nil, err
		}
		had := g.Have
		if len(missing) == 0 {
			had, err = g.Have.Sub(moved)
			if err != nil || had.IsNegative() {
				had = money.Zero(g.TargetAmount.Currency)
			}
			if err != nil {
				return nil, err
			}
		}
		out[i] = DayAmount{Day: monthEnd(months[i]), Amount: had}
	}
	return out, nil
}

// monthsMet counts the last whole months in which the goal got at least the part it had then.
func (in look) monthsMet(g goalplan.Goal) (met, months int, err error) {
	added := addedOn(g.Goal)
	if added.IsZero() {
		return 0, 0, nil
	}
	all, err := flows(g.Goal)
	if err != nil {
		return 0, 0, err
	}
	for back := 1; back <= judgedPast; back++ {
		month := dateutil.AddMonths(dateutil.MonthStart(in.Today), -back)
		next := dateutil.AddMonths(month, 1)
		if month.Before(added) {
			break // it was added later than the first of that month
		}
		if pausedIn(g.Goal, month, next) {
			continue
		}
		had, err := in.before(g, all, month)
		if err != nil {
			return 0, 0, err
		}
		part, err := goalplan.PartFrom(g.Goal, had, month)
		if err != nil {
			return 0, 0, err
		}
		if part == nil || part.IsZero() {
			continue // it asked for nothing
		}
		var got []money.Money
		for _, f := range all {
			if f.aside && !f.day.Before(month) && f.day.Before(next) {
				got = append(got, f.amount)
			}
		}
		aside, missing, err := goalplan.Sum(got, g.TargetAmount.Currency, in.Rates)
		if err != nil {
			return 0, 0, err
		}
		if len(missing) > 0 {
			continue
		}
		months++
		if aside.Amount >= part.Amount {
			met++
		}
	}
	return met, months, nil
}

// pausedIn reports whether a goal was paused on some day from one day up to another.
func pausedIn(goal domain.Goal, from, to time.Time) bool {
	for _, p := range goal.Pauses {
		if p.From.Before(to) && p.Until.After(from) {
			return true
		}
	}
	return false
}
