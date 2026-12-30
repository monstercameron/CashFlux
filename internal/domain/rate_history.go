// SPDX-License-Identifier: MIT

package domain

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
)

// RateChange records an annual interest rate (APR in percent, e.g. 7.0 for 7%) that took effect
// on From (a calendar day at midnight UTC). A zero From marks the initial rate in effect before
// the first dated change. Entries on an account are kept in ascending order of From.
type RateChange struct {
	From time.Time `json:"from,omitzero"`
	APR  float64   `json:"apr"`
}

// RateAPROn returns the annual interest rate in effect on day (calendar day UTC), and whether a
// rate is recorded. Without RateHistory, or when day is zero, it falls back to RateAPR. When
// RateHistory is present and no entry applies on or before day (for example, a loan that had no
// rate until a dated change), it returns (0, false).
func (a Account) RateAPROn(day time.Time) (float64, bool) {
	if len(a.RateHistory) == 0 || day.IsZero() {
		return a.RateAPR()
	}
	if a.InterestRateAPR == nil {
		return 0, false
	}
	d := dateutil.CalendarDayUTC(day)
	found := false
	var bestFrom time.Time
	var apr float64
	for _, rc := range a.RateHistory {
		if rc.From.IsZero() {
			if !found || bestFrom.IsZero() {
				apr, found, bestFrom = rc.APR, true, time.Time{}
			}
			continue
		}
		from := dateutil.CalendarDayUTC(rc.From)
		if !from.After(d) && (!found || bestFrom.IsZero() || !from.Before(bestFrom)) {
			apr, found, bestFrom = rc.APR, true, from
		}
	}
	if found {
		return apr, true
	}
	return 0, false
}

// RateAPROnOrZero returns the annual interest rate in effect on day, or 0 when none is recorded.
func (a Account) RateAPROnOrZero(day time.Time) float64 {
	r, _ := a.RateAPROn(day)
	return r
}

// NextRateAfter returns the first change of the interest rate after a day, and false when the rate of that
// day stays. A saved change to the rate that holds already is none.
func (a Account) NextRateAfter(day time.Time) (RateChange, bool) {
	now, known := a.RateAPROn(day)
	day = dateutil.CalendarDayUTC(day)
	next, found := RateChange{}, false
	for _, change := range a.RateHistory {
		from := dateutil.CalendarDayUTC(change.From)
		if !from.After(day) || found && !from.Before(next.From) {
			continue
		}
		if apr, _ := a.RateAPROn(from); !known || apr != now {
			next, found = RateChange{From: from, APR: apr}, true
		}
	}
	return next, found
}

// WithRateChange returns a copy of the account recording that the interest rate changed to apr
// starting on from (calendar day UTC). Dated entries strictly before from stay intact; entries on
// or after from are replaced. When RateHistory was empty and an initial InterestRateAPR existed,
// that rate is kept as the base rate for days before from; when no rate existed before, days before
// from stay unrated. A zero from replaces the rate everywhere via WithCorrectedRate.
func (a Account) WithRateChange(apr float64, from time.Time) Account {
	day := dateutil.CalendarDayUTC(from)
	if day.IsZero() {
		return a.WithCorrectedRate(&apr)
	}
	var history []RateChange
	if a.InterestRateAPR != nil {
		if len(a.RateHistory) == 0 {
			history = append(history, RateChange{APR: *a.InterestRateAPR})
		} else {
			for _, rc := range a.RateHistory {
				if rc.From.IsZero() || dateutil.CalendarDayUTC(rc.From).Before(day) {
					history = append(history, rc)
				}
			}
		}
	}
	history = append(history, RateChange{From: day, APR: apr})
	slices.SortStableFunc(history, func(x, y RateChange) int { return x.From.Compare(y.From) })
	a.RateHistory = history
	return a.WithRateAPR(apr)
}

// WithCorrectedRate returns a copy of the account replacing its rate everywhere (for a mistyped
// rate) and clearing any dated rate history.
func (a Account) WithCorrectedRate(apr *float64) Account {
	a.RateHistory = nil
	if apr == nil {
		return a.WithoutRateAPR()
	}
	return a.WithRateAPR(*apr)
}

// FirstRateDiffDay reports whether before and after have different effective interest rates on any
// day. When fromStart is true, they differ from the beginning (before the earliest dated change);
// otherwise day is the earliest calendar day on which their effective rates diverge.
func FirstRateDiffDay(before, after Account) (day time.Time, fromStart bool, changed bool) {
	var days []time.Time
	add := func(list []RateChange) {
		for _, rc := range list {
			if !rc.From.IsZero() {
				days = append(days, dateutil.CalendarDayUTC(rc.From))
			}
		}
	}
	add(before.RateHistory)
	add(after.RateHistory)
	slices.SortFunc(days, time.Time.Compare)
	days = slices.CompactFunc(days, time.Time.Equal)

	sameOn := func(d time.Time) bool {
		rb, kb := before.RateAPROn(d)
		ra, ka := after.RateAPROn(d)
		return kb == ka && (!kb || rb == ra)
	}
	if len(days) == 0 {
		if sameOn(time.Time{}) {
			return time.Time{}, false, false
		}
		return time.Time{}, true, true
	}
	if !sameOn(days[0].AddDate(0, 0, -1)) {
		return time.Time{}, true, true
	}
	for _, d := range days {
		if !sameOn(d) {
			return d, false, true
		}
	}
	return time.Time{}, false, false
}
