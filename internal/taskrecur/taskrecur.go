// SPDX-License-Identifier: MIT

// Package taskrecur contains the pure logic for recurring task auto-spawning.
// It has no syscall/js dependency and is safe to unit-test on native Go.
package taskrecur

import (
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/docexpiry"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// NextOccurrence returns the next open occurrence of a completed recurring task.
// It returns (task, true) when done.Recurrence is non-empty, or (zero, false) for
// a one-shot task.
//
// The new task carries the same Title, Notes, Priority, ParentID, RelatedType,
// RelatedID, MemberID, Recurrence and own fields as the original; Status is StatusOpen and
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
		Custom:      ownFields(done.Custom),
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

// ownFields returns the values that a task hands on. That it is the reminder for one paper is no such value.
func ownFields(custom map[string]any) map[string]any {
	out := maps.Clone(custom)
	delete(out, docexpiry.TaskField)
	if len(out) == 0 {
		return nil
	}
	return out
}

// NextSteps returns the steps that the next task of a series has: those of the finished one, all open again, and as many
// days before or after its due day as they were. below are the tasks below the finished one, each after the one it is a
// step of. A step that repeats goes on by itself, with its own steps, so it is no copy: going are the open ones, which
// move from the finished task to the next one.
func NextSteps(done, next domain.Task, below []domain.Task) (copies, going []domain.Task) {
	parents := map[string]string{done.ID: next.ID}
	for _, step := range below {
		parent, ok := parents[step.ParentID]
		if !ok {
			continue // it belongs to one that goes on by itself
		}
		if step.Recurrence != "" {
			if step.ParentID = parent; step.Status == domain.StatusOpen {
				going = append(going, step)
			}
			continue
		}
		id := StepID(done.ID, next.ID, step.ID)
		parents[step.ID] = id
		step.ID, step.ParentID, step.Custom = id, parent, ownFields(step.Custom)
		step.Status, step.DoneAt = domain.StatusOpen, time.Time{}
		if step.Due = moved(step.Due, done.Due, next.Due); step.Due.IsZero() {
			step.ReminderLeadDays = 0
		}
		copies = append(copies, step)
	}
	return copies, going
}

// moved returns the day that is as far from to as day is from from, and no day when one of them is missing.
func moved(day, from, to time.Time) time.Time {
	if day.IsZero() || from.IsZero() {
		return time.Time{}
	}
	return dateutil.DayStart(to).AddDate(0, 0, dateutil.DaysBetween(from, day))
}

// StepID makes the id of a step of the next task: rent~2:call, and rent~3:call from that one. Two devices that finish
// the same task make the same steps.
func StepID(done, next, step string) string { return next + ":" + strings.TrimPrefix(step, done+":") }

// Follows reports whether a task was made because another one was finished: it is the next one or a step of that.
func Follows(id, finished string) bool {
	next := NextID(finished)
	return id == next || strings.HasPrefix(id, next+":")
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
