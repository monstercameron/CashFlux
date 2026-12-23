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

// DueOn reports whether a schedule's day has come. One that was never planned is not due.
func (t Trigger) DueOn(today time.Time) bool {
	return t.Kind == TriggerScheduled && !t.NextRun.IsZero() &&
		!dateutil.CalendarDayUTC(t.NextRun).After(dateutil.DayStart(today))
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
