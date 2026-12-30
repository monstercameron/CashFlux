// SPDX-License-Identifier: MIT

package domain

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
)

// Stop is a time in which nobody waited for a bill, because somebody had paused, cancelled or removed it.
type Stop struct {
	From time.Time
	// GoesOn is the day on which it went on, and zero while it has not.
	GoesOn time.Time
}

// Has reports whether a day is one of that time.
func (s Stop) Has(day time.Time) bool {
	return !day.Before(s.From) && (s.GoesOn.IsZero() || day.Before(s.GoesOn))
}

// Stops returns the times in which nobody waited for the bill, the earliest first. Of a bill that was paused before there
// was a history nobody knows since when, so that time is none of them.
func (r Recurring) Stops() []Stop {
	if len(r.History) == 0 && r.CancelledOn.IsZero() && r.RemovedOn.IsZero() {
		return nil
	}
	versions := r.Versions()
	var out []Stop
	for i, v := range versions {
		if !v.Stopped || i > 0 && versions[i-1].Stopped {
			continue // it goes on in the same way
		}
		stop := Stop{From: versions.begin(i)}
		for _, w := range versions[i:] {
			if !w.Stopped {
				break
			}
			stop.GoesOn = time.Time{}
			if !w.Until.IsZero() {
				stop.GoesOn = w.Until.AddDate(0, 0, 1)
			}
		}
		if i == 0 && stop.GoesOn.IsZero() {
			stop.From = r.endedOn() // the pause has no day, but a cancellation after it has one
		}
		if !stop.From.IsZero() {
			out = append(out, stop)
		}
	}
	return out
}

// endedOn returns the day on which somebody cancelled or removed the bill, whichever came first.
func (r Recurring) endedOn() time.Time {
	first := r.CancelledOn
	if first.IsZero() || !r.RemovedOn.IsZero() && r.RemovedOn.Before(first) {
		first = r.RemovedOn
	}
	if first.IsZero() {
		return first
	}
	return dateutil.CalendarDayUTC(first)
}
