// SPDX-License-Identifier: MIT

// Package taskrecur contains the pure logic for recurring task auto-spawning.
// It has no syscall/js dependency and is safe to unit-test on native Go.
package taskrecur

import (
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// NextOccurrence returns the next open occurrence of a completed recurring task.
// It returns (task, true) when done.Recurrence is non-empty, or (zero, false) for
// a one-shot task.
//
// The new task carries the same Title, Notes, Priority, ParentID, RelatedType,
// RelatedID, MemberID, and Recurrence as the original; Status is StatusOpen and
// Source mirrors the original task's Source. The new ID is the caller-supplied
// newID (keeping ID generation outside pure logic so the package stays testable
// and deterministic).
//
// The next Due is the first day of the rhythm after done.Due that is not past on now's calendar
// day, so a task finished late does not come back overdue. A series on the 31st uses the last
// day of a shorter month and returns to the 31st afterwards. If done.Due is zero (no due date
// was ever set) the rhythm counts from now.
func NextOccurrence(done domain.Task, newID string, now time.Time) (domain.Task, bool) {
	if done.Recurrence == "" {
		return domain.Task{}, false
	}

	base := done.Due
	if base.IsZero() {
		base = now
	}
	due, anchorDay := step(done.Recurrence, dateutil.DayStart(base), done.AnchorDay)
	for today := dateutil.DayStart(now); due.Before(today); {
		due, anchorDay = step(done.Recurrence, due, anchorDay)
	}

	next := domain.Task{
		ID:          newID,
		Title:       done.Title,
		Notes:       done.Notes,
		Due:         due,
		Status:      domain.StatusOpen,
		Priority:    done.Priority,
		ParentID:    done.ParentID,
		RelatedType: done.RelatedType,
		RelatedID:   done.RelatedID,
		MemberID:    done.MemberID,
		Source:      done.Source,
		Recurrence:  done.Recurrence,
		AnchorDay:   anchorDay,
		// The reminder lead is a property of the recurring series, so each spawned
		// occurrence inherits it and surfaces its own reminder window.
		ReminderLeadDays: done.ReminderLeadDays,
		// It takes the finished task's place in the household's own order.
		Order: done.Order,
	}
	return next, true
}

// NextID makes the id of a series' next task from the finished one's: rent, rent~2, rent~3. The
// same task always leads to the same next one, so it cannot be created twice.
func NextID(id string) string {
	if i := strings.LastIndex(id, "~"); i >= 0 {
		if n, err := strconv.Atoi(id[i+1:]); err == nil && n > 1 && strconv.Itoa(n) == id[i+1:] {
			return id[:i] + "~" + strconv.Itoa(n+1)
		}
	}
	return id + "~2"
}

// step returns the day one cadence step after from, and the day of the month to remember when
// that month is too short for the series.
func step(every domain.RecurringCadence, from time.Time, anchorDay int) (time.Time, int) {
	months := 1
	switch every {
	case domain.CadenceDaily, domain.CadenceWeekly, domain.CadenceBiweekly, domain.CadenceSemimonthly:
		return every.Next(from), 0
	case domain.CadenceQuarterly:
		months = 3
	case domain.CadenceYearly:
		months = 12
	}
	endOfMonth := dateutil.AddMonths(dateutil.MonthStart(from), 1).AddDate(0, 0, -1)
	if anchorDay <= from.Day() || !from.Equal(endOfMonth) {
		anchorDay = from.Day()
	}
	first := dateutil.AddMonths(dateutil.MonthStart(from), months)
	last := dateutil.AddMonths(first, 1).AddDate(0, 0, -1)
	if anchorDay > last.Day() {
		return last, anchorDay
	}
	return first.AddDate(0, 0, anchorDay-1), 0
}

// ReminderDue reports whether an open task's in-app reminder window has opened as
// of now — i.e. it is not done, has a Due date, and (Due − ReminderLeadDays) is on
// or before now. A ReminderLeadDays of 0 means the window opens on the due date
// itself; a positive lead opens it that many days earlier. Tasks with no Due date
// are never reminder-due (there is nothing to count back from). now is in the household's time
// zone, and days are compared, so a window never opens on the evening before.
//
// This is the pure predicate the needs-attention digest uses to surface tasks
// whose deadline is approaching, before they tip into overdue.
func ReminderDue(t domain.Task, now time.Time) bool {
	if t.Status != domain.StatusOpen || t.Due.IsZero() {
		return false
	}
	window := dateutil.DayStart(t.Due).AddDate(0, 0, -t.ReminderLeadDays)
	return !window.After(dateutil.DayStart(now))
}
