// SPDX-License-Identifier: MIT

package txnfilter

import (
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
)

// Period preset values persisted with Criteria.
const (
	PeriodThisMonth       = "this-month"
	PeriodLastMonth       = "last-month"
	PeriodLastThreeMonths = "last-three-months"
	PeriodThisYear        = "this-year"
	PeriodAllDates        = "all-dates"
	PeriodCustom          = "custom"
)

// MonthPeriodPreset names an absolute calendar month as a stable period key.
func MonthPeriodPreset(year int, month time.Month) string {
	return fmt.Sprintf("month:%04d-%02d", year, month)
}

// ResolvePeriod resolves rolling presets to today's date bounds. Legacy filters
// without a preset are migrated when their stored range exactly matches a
// preset's current range; an exact calendar month gets a stable named-month key.
func (c Criteria) ResolvePeriod(now time.Time) Criteria {
	key := c.PeriodPreset
	if key == "" {
		key = InferPeriodPreset(c.From, c.To, now)
	}
	if key != PeriodCustom {
		from, to, ok := presetBounds(key, now)
		if !ok {
			// Ignore a future or malformed key and migrate its bounds instead.
			c.PeriodPreset = ""
			return c.ResolvePeriod(now)
		}
		c.From, c.To = from, to
	}
	c.PeriodPreset = key
	return c
}

// ResolvePeriodChange resolves a filter being saved against the prior persisted
// value. If only the date bounds changed while the preset key stayed the same,
// treat the new bounds as the user's period selection and infer its stable key.
func (c Criteria) ResolvePeriodChange(previous Criteria, now time.Time) Criteria {
	if (c.From != previous.From || c.To != previous.To) && (c.PeriodPreset == previous.PeriodPreset || c.PeriodPreset == "") {
		c.PeriodPreset = InferPeriodPreset(c.From, c.To, now)
	}
	return c.ResolvePeriod(now)
}

// InferPeriodPreset returns the stable key for a date range, including rolling
// presets when the range matches today's resolution. Other full calendar months
// get a month:YYYY-MM key; explicit partial ranges remain custom.
func InferPeriodPreset(from, to string, now time.Time) string {
	for _, key := range []string{PeriodAllDates, PeriodThisMonth, PeriodLastMonth, PeriodLastThreeMonths, PeriodThisYear} {
		if presetFrom, presetTo, _ := presetBounds(key, now); from == presetFrom && to == presetTo {
			return key
		}
	}
	if month, ok := fullMonth(from, to); ok {
		return MonthPeriodPreset(month.Year(), month.Month())
	}
	return PeriodCustom
}

// presetBounds returns the first and the last day of a preset, which are empty for all dates. ok is false for a
// key that has no days of its own, or that nobody knows.
func presetBounds(key string, now time.Time) (from, to string, ok bool) {
	thisMonth := dateutil.MonthStart(now)
	switch key {
	case PeriodThisMonth:
		return monthsFrom(thisMonth, 1)
	case PeriodLastMonth:
		return monthsFrom(dateutil.AddMonths(thisMonth, -1), 1)
	case PeriodLastThreeMonths:
		return monthsFrom(dateutil.AddMonths(thisMonth, -2), 3)
	case PeriodThisYear:
		return monthsFrom(time.Date(now.Year(), time.January, 1, 0, 0, 0, 0, time.UTC), 12)
	case PeriodAllDates:
		return "", "", true
	}
	month, named := strings.CutPrefix(key, "month:")
	first, err := time.Parse("2006-01", month)
	if !named || err != nil {
		return "", "", false
	}
	return monthsFrom(first, 1)
}

func monthsFrom(first time.Time, months int) (from, to string, ok bool) {
	last := dateutil.AddMonths(first, months).AddDate(0, 0, -1)
	return first.Format(time.DateOnly), last.Format(time.DateOnly), true
}

// fullMonth returns the month whose first and last day are given.
func fullMonth(from, to string) (time.Time, bool) {
	first, err := time.Parse(time.DateOnly, from)
	if err != nil || first.Day() != 1 {
		return time.Time{}, false
	}
	_, last, _ := monthsFrom(first, 1)
	return first, to == last
}

// PeriodChanged reports whether two criteria name a different period: other date
// bounds, or the same bounds under another preset. The UI saves such a change at
// once, because a period the user picked has to be there after a reload.
func PeriodChanged(prev, next Criteria) bool {
	return prev.From != next.From || prev.To != next.To || prev.PeriodPreset != next.PeriodPreset
}
