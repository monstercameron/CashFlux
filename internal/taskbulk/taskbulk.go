// SPDX-License-Identifier: MIT

// Package taskbulk holds the two rules of working on several to-dos at once that
// need no other data: where a reschedule moves a due date, and which rows a
// shift-click covers. The edits themselves are commands of internal/kernel/tasks.
package taskbulk

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// DueShift names where a bulk edit moves the due date.
//
// The targets are ABSOLUTE (today, tomorrow, next week, next month) rather than
// relative offsets applied to each task's own date, because the point of a bulk
// reschedule is to land a scattered pile on one day. Applying "+7 days" to a
// mixed selection just produces a differently-scattered pile. PushWeek is the
// one relative option, for the "these are all a week behind" case where keeping
// their relative order matters.
type DueShift string

const (
	// ShiftNone leaves the due date alone.
	ShiftNone DueShift = ""
	// ShiftToday moves the due date to today.
	ShiftToday DueShift = "today"
	// ShiftTomorrow moves the due date to tomorrow.
	ShiftTomorrow DueShift = "tomorrow"
	// ShiftNextWeek moves the due date to a week from today.
	ShiftNextWeek DueShift = "next-week"
	// ShiftNextMonth moves the due date to a month from today.
	ShiftNextMonth DueShift = "next-month"
	// ShiftPushWeek adds seven days to each task's OWN due date, preserving the
	// order of a set that has slipped together. A task with no due date falls
	// back to a week from today — there is nothing to push otherwise.
	ShiftPushWeek DueShift = "push-week"
	// ShiftClear removes the due date.
	ShiftClear DueShift = "clear"
)

// Valid reports whether s says where to move a date.
func (s DueShift) Valid() bool {
	switch s {
	case ShiftToday, ShiftTomorrow, ShiftNextWeek, ShiftNextMonth, ShiftPushWeek, ShiftClear:
		return true
	}
	return false
}

// Unassigned is the assignee picker's value for "take the owner off these tasks".
// Empty cannot mean that there, because it is the picker's "nothing chosen yet".
const Unassigned = "-"

// DueAfter reports the due date a shift produces for task t at time now, and
// whether the task ends up with a due date at all. now is in the household's time
// zone. Dates are calendar days in the form every record date is stored in, and
// "next month" on the 31st lands on the last day of a shorter month.
func DueAfter(t domain.Task, s DueShift, now time.Time) (time.Time, bool) {
	today := dateutil.DayStart(now)
	switch s {
	case ShiftToday:
		return today, true
	case ShiftTomorrow:
		return today.AddDate(0, 0, 1), true
	case ShiftNextWeek:
		return today.AddDate(0, 0, 7), true
	case ShiftNextMonth:
		return dateutil.AddMonthsClamped(today, 1), true
	case ShiftPushWeek:
		if t.Due.IsZero() {
			return today.AddDate(0, 0, 7), true
		}
		return dateutil.DayStart(t.Due).AddDate(0, 0, 7), true
	case ShiftClear:
		return time.Time{}, false
	}
	return t.Due, !t.Due.IsZero()
}

// Range returns every id in order between a and b inclusive, for shift-click
// range selection. It returns nil when either anchor is missing from order,
// rather than guessing at a partial range.
func Range(order []string, a, b string) []string {
	ai, bi := -1, -1
	for i, id := range order {
		if id == a {
			ai = i
		}
		if id == b {
			bi = i
		}
	}
	if ai < 0 || bi < 0 {
		return nil
	}
	if ai > bi {
		ai, bi = bi, ai
	}
	return order[ai : bi+1]
}
