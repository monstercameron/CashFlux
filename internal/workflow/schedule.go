// SPDX-License-Identifier: MIT

package workflow

import (
	"regexp"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/savings"
)

// farBehind is how long ago a planned day can be before the schedule starts afresh from today
// instead of being walked forward to it.
const farBehind = 5 * 366 * 24 * time.Hour

// Planned returns the trigger with a next run after today. A schedule that never had one, or whose
// day has passed, gets the first day of its rhythm that is still to come, so that several missed
// turns count as one. Any other trigger is returned as it is.
func (t Trigger) Planned(today time.Time) Trigger {
	if t.Kind != TriggerScheduled {
		return t
	}
	today = dateutil.DayStart(today)
	turn := domain.Recurring{Cadence: t.Cadence, NextDue: dateutil.CalendarDayUTC(t.NextRun), DueDay: t.Day}
	if t.NextRun.IsZero() || today.Sub(turn.NextDue) > farBehind {
		turn.NextDue, turn.DueDay = today, 0
	}
	for !turn.NextDue.After(today) {
		turn = turn.Advance()
	}
	t.NextRun, t.Day = turn.NextDue, turn.DueDay
	return t
}

// HandledKey and the id of a workflow name the value that holds its last turn: the day it was planned for, a space and
// the day it was carried out, because turns that were missed count as one. With the id of a bill behind it, it is the
// last due date of that bill.
const HandledKey = "workflow-handled:"

// GoneOn moves a schedule on when its turn was carried out before and somebody took it back. handled is what HandledKey
// names, or "".
func (t Trigger) GoneOn(handled string) (Trigger, error) {
	day, until, _ := strings.Cut(handled, " ")
	if handled == "" || t.NextRun.IsZero() || dateutil.FormatDate(t.NextRun) > day {
		return t, nil
	}
	last, err := dateutil.ParseDate(until)
	if err != nil {
		return t, err
	}
	return t.Planned(last), nil
}

// DueOn reports whether a schedule's day has come. One that was never planned is not due.
func (t Trigger) DueOn(today time.Time) bool {
	return t.Kind == TriggerScheduled && !t.NextRun.IsZero() &&
		!dateutil.CalendarDayUTC(t.NextRun).After(dateutil.DayStart(today))
}

// Begun returns a workflow that is about to be saved with the day from which the due dates of bills count for it. That is
// the day on which it was made or switched on, that day included, whenever the app is opened next. before is what was
// saved so far, or the zero value: one that waited for bills already goes on with the day it has.
func Begun(w, before Workflow, today time.Time) Workflow {
	switch waits := func(w Workflow) bool { return w.Enabled && w.Trigger.Kind == TriggerBillDue }; {
	case !waits(w):
		w.Trigger.Since = time.Time{}
	case waits(before):
		w.Trigger.Since = before.Trigger.Since
	default:
		w.Trigger.Since = dateutil.CalendarDayUTC(today)
	}
	return w
}

// PeriodPlaceholder is the part of a transfer's key that stands for the period it happens in.
const PeriodPlaceholder = "{period}"

// frozenPeriod matches the end of a key that was given a fixed month when it was created.
var frozenPeriod = regexp.MustCompile(`:\d{4}-\d{2}$`)

// KeyIn fills the period of day into a transfer's key. A transfer happens once per filled key:
// once a week for a weekly schedule, and once a month for a monthly one and for longer ones. A key
// that carries the month it was created in gets the current period instead, because it would
// otherwise only ever work once.
func KeyIn(key string, cadence domain.RecurringCadence, day time.Time) string {
	period := savings.PeriodKey(day, string(cadence))
	if cadence == domain.CadenceSemimonthly {
		half := "-a"
		if day.Day() >= 15 {
			half = "-b"
		}
		period += half
	}
	if strings.Contains(key, PeriodPlaceholder) {
		return strings.ReplaceAll(key, PeriodPlaceholder, period)
	}
	return frozenPeriod.ReplaceAllLiteralString(key, ":"+period)
}

// DueCause names one due date of a bill as the cause of a run.
func DueCause(recurringID string, due time.Time) string {
	return recurringID + "@" + dateutil.FormatDate(dateutil.CalendarDayUTC(due))
}
