// SPDX-License-Identifier: MIT

package domain

import (
	"slices"
	"time"
)

// DueMove puts one payment of a recurring item on another day. The rhythm of the item stays as it is,
// so the payment after it keeps its own day.
type DueMove struct {
	// From is the day of the payment in the rhythm. The payment keeps that name everywhere: what is
	// paid, skipped, booked or matched is stored under it.
	From time.Time `json:"from"`
	// To is the day on which it is due instead.
	To time.Time `json:"to"`
}

// Payment is one payment of a recurring item.
type Payment struct {
	// Scheduled is its day in the rhythm, which names it.
	Scheduled time.Time
	// Day is when it is due: Scheduled, unless somebody moved it.
	Day time.Time
}

func sameDay(a, b time.Time) bool {
	y, m, d := a.Date()
	year, month, day := b.Date()
	return y == year && m == month && d == day
}

// DayOf returns the day on which the payment that the rhythm puts on scheduled is due.
func (r Recurring) DayOf(scheduled time.Time) time.Time {
	for _, move := range r.Moves {
		if sameDay(move.From, scheduled) {
			year, month, day := move.To.Date()
			return time.Date(year, month, day, scheduled.Hour(), scheduled.Minute(), scheduled.Second(), scheduled.Nanosecond(), scheduled.Location())
		}
	}
	return scheduled
}

// ScheduledOn returns the day in the rhythm of the payment that is due on a day, which names it. It
// takes the name too, and returns any other day as it is.
func (r Recurring) ScheduledOn(day time.Time) time.Time {
	for _, move := range r.Moves {
		if sameDay(move.To, day) {
			return move.From
		}
	}
	return day
}

// Payments returns the payments that are due from from to until, both included, by day. Each one is
// there once, on the day it is due. The limits are those of DueDates.
func (r Recurring) Payments(from, until time.Time) []Payment {
	var out []Payment
	add := func(scheduled time.Time) {
		day := r.DayOf(scheduled)
		if !day.Before(from) && !day.After(until) {
			out = append(out, Payment{Scheduled: scheduled, Day: day})
		}
	}
	for _, scheduled := range r.DueDates(from, until) {
		add(scheduled)
	}
	for _, move := range r.Moves {
		// One whose day in the rhythm is outside can still be due inside.
		for _, scheduled := range r.DueDates(move.From, endOf(move.From)) {
			if scheduled.Before(from) || scheduled.After(until) {
				add(scheduled)
			}
		}
	}
	slices.SortStableFunc(out, byDueDay)
	return out
}

// OpenPayments is Payments without those before the next due date, which are dealt with.
func (r Recurring) OpenPayments(from, until time.Time) []Payment {
	if r.NextDue.IsZero() {
		return nil
	}
	last := until
	for _, move := range r.Moves {
		if move.From.After(last) {
			last = endOf(move.From) // It can be due before its day in the rhythm.
		}
	}
	var out []Payment
	for i, scheduled := 0, r.NextDue; i < maxDueDates && !scheduled.After(last) && !r.Ended(scheduled); i, scheduled = i+1, r.DueAfter(scheduled) {
		if day := r.DayOf(scheduled); !day.Before(from) && !day.After(until) {
			out = append(out, Payment{Scheduled: scheduled, Day: day})
		}
	}
	slices.SortStableFunc(out, byDueDay)
	return out
}

// MovedAway reports whether the payment that the rhythm puts on a day is due on another one. MovedIn has
// the same payments where they are due. Both are for lists that walk over the rhythm themselves.
func (r Recurring) MovedAway(scheduled time.Time) bool { return !r.DayOf(scheduled).Equal(scheduled) }

// MovedIn returns the open payments that somebody put on a day from from to until, both included.
func (r Recurring) MovedIn(from, until time.Time) []Payment {
	if len(r.Moves) == 0 {
		return nil
	}
	return slices.DeleteFunc(r.OpenPayments(from, until), func(p Payment) bool { return p.Day.Equal(p.Scheduled) })
}

// MovedOut returns the payments that the rhythm puts on a day from from to until, both included, and that
// are due outside. A list needs them to know which statement of a debt such a payment stands for.
func (r Recurring) MovedOut(from, until time.Time) []Payment {
	var out []Payment
	for _, move := range r.Moves {
		for _, scheduled := range r.DueDates(move.From, endOf(move.From)) {
			day := r.DayOf(scheduled)
			if !scheduled.Before(from) && !scheduled.After(until) && (day.Before(from) || day.After(until)) {
				out = append(out, Payment{Scheduled: scheduled, Day: day})
			}
		}
	}
	return out
}

func byDueDay(a, b Payment) int { return a.Day.Compare(b.Day) }

// NextPayment returns the first payment from NextDue on that is due on or after a day. It is false when
// there is none.
func (r Recurring) NextPayment(from time.Time) (Payment, bool) {
	if r.NextDue.IsZero() {
		return Payment{}, false
	}
	for i, scheduled := 0, r.NextDue; i < maxDueDates && !r.Ended(scheduled); i, scheduled = i+1, r.DueAfter(scheduled) {
		if day := r.DayOf(scheduled); !day.Before(from) {
			return Payment{Scheduled: scheduled, Day: day}, true
		}
	}
	return Payment{}, false
}

// Move returns a copy whose payment on scheduled is due on another day. Moving it to its own day puts
// it back. It is for the next open payment, so moves of the payments before it are used up and dropped. The new day
// lies between the payments before and after this one, and what the payment costs stays the same.
func (r Recurring) Move(scheduled, to time.Time) Recurring {
	r.PastAmounts = r.amountsFor(r.DayOf(scheduled), to)
	r = r.withMoves(func(move DueMove) bool { return move.From.After(scheduled) && !sameDay(move.From, scheduled) })
	if !sameDay(scheduled, to) {
		r.Moves = append(r.Moves, DueMove{From: scheduled, To: to})
	}
	return r
}

// Fitting returns a copy without the moves that no longer fit the rhythm, as after a change of it: their
// payment is gone, or would be due after the next one or before the last one.
func (r Recurring) Fitting() Recurring {
	return r.withMoves(func(move DueMove) bool {
		scheduled := r.DueDates(move.From, endOf(move.From))
		if len(scheduled) != 1 || r.passed(move) {
			return false
		}
		to := r.DayOf(scheduled[0])
		return to.After(r.DueBefore(scheduled[0])) && to.Before(r.DueAfter(scheduled[0]))
	})
}

func (r Recurring) passed(move DueMove) bool {
	return move.From.Before(r.NextDue) && !sameDay(move.From, r.NextDue)
}

// withMoves returns a copy with some of the moves, which does not share them with r.
func (r Recurring) withMoves(keep func(DueMove) bool) Recurring {
	var kept []DueMove
	for _, move := range r.Moves {
		if keep(move) {
			kept = append(kept, move)
		}
	}
	r.Moves = kept
	return r
}

func endOf(day time.Time) time.Time {
	year, month, date := day.Date()
	return time.Date(year, month, date, 23, 59, 59, 0, day.Location())
}
