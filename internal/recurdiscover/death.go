// SPDX-License-Identifier: MIT

package recurdiscover

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// StopSignal reports an active commitment that appears to have stopped: two or
// more consecutive expected occurrences have gone unmatched past their grace
// window.
type StopSignal struct {
	CommitmentID string
	// MissedCount is how many consecutive expected occurrences are overdue past
	// the grace window.
	MissedCount int
	// LastSeen is the last matched occurrence date fed in.
	LastSeen time.Time
	// NextExpected is the first missed occurrence date (the one that should have
	// arrived first).
	NextExpected time.Time
}

// DetectStopped reports whether a commitment appears to have stopped. Given the
// evidence of its last cycle, the current time, and a grace window (extra days a
// charge may lag before it counts as missed), it steps expected occurrences forward
// from the last one and counts how many fall due (plus grace) before now. Two or
// more missed in a row is a "seems stopped" signal.
func DetectStopped(commitmentID string, seen Evidence, now time.Time, graceDays int) (StopSignal, bool) {
	lastSeen := seen.LastSeen
	if seen.Cadence == CadenceUnknown || lastSeen.IsZero() {
		return StopSignal{}, false
	}
	cutoff := dayOf(now).AddDate(0, 0, -graceDays)
	var missed int
	var firstMissed time.Time
	due := scheduleOf(seen)
	exp := due.DueAfter(due.NextDue)
	for !dayOf(exp).After(cutoff) {
		if missed == 0 {
			firstMissed = dayOf(exp)
		}
		missed++
		if missed > 1000 { // safety against a pathological cadence
			break
		}
		exp = due.DueAfter(exp)
	}
	if missed < 2 {
		return StopSignal{}, false
	}
	return StopSignal{
		CommitmentID: commitmentID,
		MissedCount:  missed,
		LastSeen:     dayOf(lastSeen),
		NextExpected: firstMissed,
	}, true
}

// scheduleOf is the schedule that the evidence speaks for, at its last occurrence. A charge twice a month
// belongs to the closer one of its two days, and one at the end of a short month to its usual day.
func scheduleOf(seen Evidence) domain.Recurring {
	out := domain.Recurring{Cadence: DomainCadence(seen.Cadence), MonthDays: seen.MonthDays, NextDue: dayOf(seen.LastSeen)}
	switch {
	case seen.Cadence == CadenceSemimonthly:
		out.NextDue = seen.MonthDays.Nearest(out.NextDue)
	case out.Cadence.Months() > 0:
		out.DueDay = seen.AnchorDay
	}
	return out
}
