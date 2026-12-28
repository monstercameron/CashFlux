// SPDX-License-Identifier: MIT

package apphost

import (
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
)

// plainWeeks is how days fall into weeks: their first day, and a payday or none.
type plainWeeks struct {
	first  time.Weekday
	payday time.Time
}

// nominal is the period with a day as a calendar on the wall has it. The last day is not in it.
func (w plainWeeks) nominal(period budgets.Period, day time.Time) (start, end time.Time) {
	switch period {
	case budgets.Weekly:
		for start = day; start.Weekday() != w.first; start = start.AddDate(0, 0, -1) {
		}
		return start, start.AddDate(0, 0, 7)
	case budgets.EveryTwoWeeks:
		first := w.payday
		if first.IsZero() { // The two weeks from the first such day of 2006 on that is not before Monday, January 2.
			for first = utcDay(2006, 1, 2); first.Weekday() != w.first; first = first.AddDate(0, 0, 1) {
			}
		}
		for start = day; plainDays(first, start)%14 != 0; start = start.AddDate(0, 0, -1) {
		}
		return start, start.AddDate(0, 0, 14)
	case budgets.TwiceAMonth:
		if day.Day() < 16 {
			return utcDay(day.Year(), day.Month(), 1), utcDay(day.Year(), day.Month(), 16)
		}
		return utcDay(day.Year(), day.Month(), 16), utcDay(day.Year(), day.Month()+1, 1)
	case budgets.Quarterly:
		first := (day.Month()-1)/3*3 + 1
		return utcDay(day.Year(), first, 1), utcDay(day.Year(), first+3, 1)
	case budgets.Yearly:
		return utcDay(day.Year(), 1, 1), utcDay(day.Year()+1, 1, 1)
	}
	return utcDay(day.Year(), day.Month(), 1), utcDay(day.Year(), day.Month()+1, 1)
}

func plainDays(from, to time.Time) int { return int(to.Sub(from).Hours()) / 24 }

// plainSame reports that a rhythm has the same periods by two kinds of weeks.
func plainSame(period budgets.Period, one, other plainWeeks) bool {
	first, _ := one.nominal(period, utcDay(2026, 1, 1))
	second, _ := other.nominal(period, utcDay(2026, 1, 1))
	return first.Equal(second)
}

// plainStretch is a time in which a budget has one rhythm and one kind of weeks.
type plainStretch struct {
	from   time.Time
	period budgets.Period
	weeks  plainWeeks
}

// plainBudget is a budget on paper: what holds from which day on, what was added to a period, by its first day, and
// what was spent on each day.
type plainBudget struct {
	stretches []plainStretch
	amounts   map[time.Time]int64 // for a whole period, by the day from which each holds
	raised    map[time.Time]int64
	spent     map[time.Time]int64
	carry     bool
	most      int64 // how many whole amounts are carried over at most, 0 for no limit

	earlier []plainBefore // before each change of the weeks in the running period
}

// plainBefore is what was before a change of the weeks that cut a period on a day.
type plainBefore struct {
	stretches []plainStretch
	cut       time.Time
}

func (b *plainBudget) begins() time.Time { return b.stretches[0].from }

func (b *plainBudget) stretch(day time.Time) int {
	i := len(b.stretches) - 1
	for i > 0 && b.stretches[i].from.After(day) {
		i--
	}
	return i
}

// amount is what a whole period that begins on a day has.
func (b *plainBudget) amount(start time.Time) int64 {
	last, minor := time.Time{}, int64(0)
	for from, is := range b.amounts {
		if !from.After(start) && from.After(last) {
			last, minor = from, is
		}
	}
	return minor
}

// around is the period with a day, cut where another stretch begins.
func (b *plainBudget) around(day time.Time) (start, end time.Time) {
	i := b.stretch(day)
	s := b.stretches[i]
	start, end = s.weeks.nominal(s.period, day)
	if start.Before(s.from) {
		start = s.from
	}
	if i+1 < len(b.stretches) && b.stretches[i+1].from.Before(end) {
		end = b.stretches[i+1].from
	}
	return start, end
}

// plainLine is what a page has to say of a period.
type plainLine struct {
	From, To                                    string
	Base, Raised, CarriedIn, Limit, Spent, Left int64
}

// lines are all periods from the first one to the one with a day, each from the one before.
func (b *plainBudget) lines(until time.Time) []plainLine {
	var out []plainLine
	left := int64(0)
	for day := b.begins(); !day.After(until); {
		start, end := b.around(day)
		s := b.stretches[b.stretch(day)]
		first, last := s.weeks.nominal(s.period, day)
		whole := b.amount(start)
		amount := roundHalfAway(whole, int64(plainDays(start, end)), int64(plainDays(first, last)))
		carried := int64(0)
		if b.carry && len(out) > 0 {
			if carried = left; b.most > 0 {
				carried = min(carried, b.most*whole)
			}
		}
		spent := int64(0)
		for d := start; d.Before(end); d = d.AddDate(0, 0, 1) {
			spent += b.spent[d]
		}
		limit := amount + b.raised[start] + carried
		left = limit - spent
		out = append(out, plainLine{From: start.Format(time.DateOnly), To: end.AddDate(0, 0, -1).Format(time.DateOnly),
			Base: amount, Raised: b.raised[start], CarriedIn: carried, Limit: limit, Spent: spent, Left: left})
		day = end
	}
	return out
}

// moveRaises puts what was added to a period where it belongs after a change from a day on: from the period that runs to
// the one that runs now, and from another one that the change takes in to the one with its middle. What was before
// keeps its own.
func (b *plainBudget) moveRaises(was plainBudget, from, today time.Time) {
	running, _ := was.around(today)
	moved := map[time.Time]int64{}
	for day, minor := range was.raised {
		start, end := was.around(day)
		to := day
		switch {
		case start.Equal(running):
			to, _ = b.around(today)
		case !start.Before(from):
			to, _ = b.around(start.AddDate(0, 0, plainDays(start, end)/2))
		}
		moved[to] += minor
	}
	b.raised = moved
}

// moveAmounts puts amounts that hold from a later period on where that begins with other weeks: at the new period with its
// middle, but not before their month. The others stay on their day.
func (b *plainBudget) moveAmounts(was plainBudget, today time.Time) {
	moved := map[time.Time]int64{}
	for _, day := range slices.SortedFunc(maps.Keys(was.amounts), time.Time.Compare) {
		to := day
		if day.After(today) {
			start, end := was.around(day)
			s := b.stretches[len(b.stretches)-1]
			first, after := s.weeks.nominal(s.period, start.AddDate(0, 0, plainDays(start, end)/2))
			if to = first; first.Before(utcDay(day.Year(), day.Month(), 1)) {
				to = after
			}
		}
		moved[to] = was.amounts[day]
	}
	b.amounts = moved
}

// setAmount is another amount for good, today. A week or two weeks that began in the month before keep theirs, and
// the running one gets the difference for itself.
func (b *plainBudget) setAmount(minor int64, today time.Time) {
	start, end := b.around(today)
	s := b.stretches[b.stretch(today)]
	from := start
	if start.Before(utcDay(today.Year(), today.Month(), 1)) && (s.period == budgets.Weekly || s.period == budgets.EveryTwoWeeks) {
		from = end
		first, last := s.weeks.nominal(s.period, today)
		has := roundHalfAway(b.amount(start), int64(plainDays(start, end)), int64(plainDays(first, last))) + b.raised[start]
		b.raised[start] += max(minor-b.amount(from), min(-has, 0))
	}
	b.holds(from, minor)
}

// holds lets an amount hold from a day on, for good.
func (b *plainBudget) holds(from time.Time, minor int64) {
	b.amounts = maps.Clone(b.amounts)
	maps.DeleteFunc(b.amounts, func(day time.Time, _ int64) bool { return !day.Before(from) })
	b.amounts[from] = minor
}

// from lets a stretch begin, which ends all that begin later.
func (b *plainBudget) from(next plainStretch) {
	kept := slices.DeleteFunc(slices.Clone(b.stretches), func(s plainStretch) bool { return !s.from.Before(next.from) })
	b.stretches = append(kept, next)
}

// changeWeeks is another first day of the week or another payday, today. It counts from the first day of its period with
// today on, but not from before the period that runs or before the month. A second change in the same period is
// one instead of the first, unless that was in the month before.
func (b *plainBudget) changeWeeks(next plainWeeks, today time.Time) {
	if now := b.stretches[b.stretch(today)]; plainSame(now.period, now.weeks, next) {
		return
	}
	month := utcDay(today.Year(), today.Month(), 1)
	for len(b.earlier) > 0 && !b.earlier[len(b.earlier)-1].cut.Before(month) {
		last := b.earlier[len(b.earlier)-1]
		before := plainBudget{stretches: last.stretches}
		running, _ := b.around(today)
		then, _ := before.around(today)
		if !running.Equal(last.cut) || then.After(last.cut) && !then.Equal(before.begins()) {
			break
		}
		if _, amount := b.amounts[last.cut]; amount && then.Before(last.cut) {
			break // Since then there is a new amount, from that day on.
		}
		was := *b
		b.stretches, b.earlier = last.stretches, b.earlier[:len(b.earlier)-1]
		b.moveAmounts(was, today)
		b.moveBegin(was)
		b.moveRaises(was, today, today)
	}
	now := b.stretches[b.stretch(today)]
	if plainSame(now.period, now.weeks, next) {
		return
	}
	first, _ := next.nominal(now.period, today)
	was := *b
	b.earlier = append(slices.Clone(b.earlier), plainBefore{stretches: was.stretches})
	now.weeks = next
	if running, _ := b.around(today); len(b.stretches) == 1 && running.Equal(b.begins()) && first.Before(running) && !first.Before(month) {
		now.from = first // The first period has none before it, and begins earlier.
	} else {
		now.from = slices.MaxFunc([]time.Time{running, first, month}, time.Time.Compare)
	}
	b.earlier[len(b.earlier)-1].cut = now.from
	b.from(now)
	b.moveAmounts(was, today)
	b.moveBegin(was)
	b.moveRaises(was, today, today)
}

// moveBegin lets the first amount hold from the first day of the budget on.
func (b *plainBudget) moveBegin(was plainBudget) {
	if minor := was.amounts[was.begins()]; !was.begins().Equal(b.begins()) {
		delete(b.amounts, was.begins())
		b.amounts[b.begins()] = minor
	}
}

// changeRhythm is another rhythm with its amount, today, by the weeks of the household.
func (b *plainBudget) changeRhythm(period budgets.Period, amount int64, weeks plainWeeks, today time.Time) {
	was := *b
	start, _ := weeks.nominal(period, today)
	if month := utcDay(today.Year(), today.Month(), 1); start.Before(month) {
		start = month
	}
	b.from(plainStretch{from: start, period: period, weeks: weeks})
	b.holds(start, amount)
	b.earlier = nil
	b.moveRaises(was, start, today)
}
