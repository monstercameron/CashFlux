// SPDX-License-Identifier: MIT

package domain

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
)

// SpreadSpan is a half-open range of calendar days [From, Until) during which a recurring bill
// was spread across months (money put aside for it). A zero Until means it is still open.
type SpreadSpan struct {
	From  time.Time `json:"from"`
	Until time.Time `json:"until,omitzero"`
}

// HasSpread reports whether this bill is currently spread or was ever spread during a recorded span.
func (r Recurring) HasSpread() bool {
	return len(r.SpreadSpans) > 0 || r.Smooths()
}

// SpreadOn reports whether money was put aside for this bill on the given calendar day.
// Older records without SpreadSpans fall back to Smooths() from CreatedAt on.
func (r Recurring) SpreadOn(day time.Time) bool {
	if r.Cadence.Months() <= 1 {
		return false
	}
	d := dateutil.CalendarDayUTC(day)
	if len(r.SpreadSpans) == 0 {
		if !r.Smooths() || r.Paused {
			return false
		}
		if !r.CreatedAt.IsZero() && d.Before(dateutil.CalendarDayUTC(r.CreatedAt)) {
			return false
		}
		if !r.CancelledOn.IsZero() && !d.Before(dateutil.CalendarDayUTC(r.CancelledOn)) {
			return false
		}
		if !r.RemovedOn.IsZero() && !d.Before(dateutil.CalendarDayUTC(r.RemovedOn)) {
			return false
		}
		return true
	}
	for _, s := range r.SpreadSpans {
		from := dateutil.CalendarDayUTC(s.From)
		if d.Before(from) {
			continue
		}
		if s.Until.IsZero() || d.Before(dateutil.CalendarDayUTC(s.Until)) {
			return true
		}
	}
	return false
}

// SyncSpread updates SpreadSpans so it matches whether the bill is actively spread as of today.
// before is the bill's previous state (zero value for a newly added bill).
func (r Recurring) SyncSpread(before Recurring, today time.Time) Recurring {
	day := dateutil.CalendarDayUTC(today)
	spans := slices.Clone(before.SpreadSpans)
	// Seed an open span for an older record that was already spread without SpreadSpans.
	if len(spans) == 0 && before.Smooths() && before.Active() {
		start := time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC)
		if !before.CreatedAt.IsZero() {
			start = dateutil.CalendarDayUTC(before.CreatedAt)
		}
		spans = append(spans, SpreadSpan{From: start})
	}
	want := r.Smooths() && r.Active()
	n := len(spans)
	open := n > 0 && spans[n-1].Until.IsZero()
	switch {
	case want && !open:
		if n > 0 && dateutil.CalendarDayUTC(spans[n-1].Until).Equal(day) {
			spans[n-1].Until = time.Time{}
		} else {
			spans = append(spans, SpreadSpan{From: day})
		}
	case !want && open:
		if dateutil.CalendarDayUTC(spans[n-1].From).Equal(day) {
			spans = spans[:n-1]
		} else {
			spans[n-1].Until = day
		}
	}
	if len(spans) == 0 {
		spans = nil
	}
	r.SpreadSpans = spans
	return r
}

// SpreadFirstCycle returns when spreading first began and the first due date on or after that day.
// Both are zero for older records without SpreadSpans and without CreatedAt.
func (r Recurring) SpreadFirstCycle() (began, firstDue time.Time) {
	if len(r.SpreadSpans) > 0 {
		began = dateutil.CalendarDayUTC(r.SpreadSpans[0].From)
	} else if !r.CreatedAt.IsZero() {
		began = dateutil.CalendarDayUTC(r.CreatedAt)
	}
	if began.IsZero() || r.NextDue.IsZero() || r.Cadence.Months() < 2 {
		return time.Time{}, time.Time{}
	}
	if days := r.Payments(began, began.AddDate(0, r.Cadence.Months()+1, 1)); len(days) > 0 {
		firstDue = days[0].Scheduled
	}
	return began, firstDue
}
