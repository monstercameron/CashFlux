// SPDX-License-Identifier: MIT

package budgeting

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// PreviousPeriodRange returns the budget period immediately before the period
// containing ref. It keeps rollover UI and tests on the same period math as
// Evaluate/EnvelopeAvailable.
func PreviousPeriodRange(period domain.Period, ref time.Time, weekStart time.Weekday) (start, end time.Time) {
	return PreviousPeriodRangeAnchored(period, ref, weekStart, time.Time{})
}

// PreviousPeriodRangeAnchored returns the period immediately before the
// anchored period containing ref. The anchor applies to biweekly periods.
func PreviousPeriodRangeAnchored(period domain.Period, ref time.Time, weekStart time.Weekday, anchor time.Time) (start, end time.Time) {
	curStart, _ := PeriodRangeAnchored(period, ref, weekStart, anchor)
	return PeriodRangeAnchored(period, curStart.Add(-time.Nanosecond), weekStart, anchor)
}

// PeriodKey returns the stable UTC calendar-date key for the period containing
// ref. Persisted boosts and recurring-period markers should all use this key.
func PeriodKey(period domain.Period, ref time.Time, anchor time.Time) string {
	return PeriodKeyWithWeekStart(period, ref, anchor, time.Monday)
}

// PeriodKeyWithWeekStart returns a stable UTC calendar-date key for the period
// containing ref, honoring the configured first day of the week.
func PeriodKeyWithWeekStart(period domain.Period, ref, anchor time.Time, weekStart time.Weekday) string {
	start, _ := PeriodRangeAnchored(period, ref, weekStart, anchor)
	return dateutil.FormatDate(start)
}

