// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// The words of the address for a time that need not be one month or year.
const (
	monthsKey  = "months"
	fromKey    = "from"
	toKey      = "to"
	againstKey = "against"
	allTime    = "all"
)

const (
	monthLayout = "2006-01"
	yearLayout  = "2006"
)

// Range is the time a page shows, as its address says it. One of the fields before Against is set,
// or none when the address says nothing or nothing that can be read.
type Range struct {
	Month string // 2026-12
	Year  string // 2026
	// Months is that many months up to today, the running one included.
	Months int
	// All is everything there is.
	All bool
	// From and To are both included.
	From, To time.Time
	// Against is what to compare with: AgainstBefore, AgainstYear, AgainstNone, or empty for what
	// is usual on the page.
	Against string
}

// The values of Range.Against.
const (
	AgainstBefore = "before" // the time just before, as long as this one
	AgainstYear   = "year"   // the same time a year before
	AgainstNone   = "none"
)

// RangeOf reads the time from the address: month=2026-12, year=2026, months=12, months=all, or
// from=2026-12-01&to=2026-12-07, and against. Of several the first one counts.
func RangeOf(rc *router.Context) rx.Getter[Range] {
	return func(t *rx.Track) Range {
		words := url.Values{}
		for _, key := range rangeKeys { // all of them, so that every one is followed
			words.Set(key, rc.Query(t, key))
		}
		return readRange(words)
	}
}

var rangeKeys = []string{monthKey, yearKey, monthsKey, fromKey, toKey, againstKey}

func readRange(words url.Values) Range {
	r := Range{}
	if against := words.Get(againstKey); slices.Contains([]string{AgainstBefore, AgainstYear, AgainstNone}, against) {
		r.Against = against
	}
	is := func(key, layout string) bool { _, err := time.Parse(layout, words.Get(key)); return err == nil }
	months, err := strconv.Atoi(words.Get(monthsKey))
	switch {
	case is(monthKey, monthLayout):
		r.Month = words.Get(monthKey)
	case is(yearKey, yearLayout):
		r.Year = words.Get(yearKey)
	case words.Get(monthsKey) == allTime:
		r.All = true
	case err == nil && months > 0 && months <= 1200:
		r.Months = months
	case is(fromKey, time.DateOnly) && is(toKey, time.DateOnly) && words.Get(fromKey) <= words.Get(toKey):
		r.From, _ = time.Parse(time.DateOnly, words.Get(fromKey))
		r.To, _ = time.Parse(time.DateOnly, words.Get(toKey))
	}
	return r
}

func (r Range) words() url.Values {
	words := url.Values{}
	switch {
	case r.Month != "":
		words.Set(monthKey, r.Month)
	case r.Year != "":
		words.Set(yearKey, r.Year)
	case r.All:
		words.Set(monthsKey, allTime)
	case r.Months > 0:
		words.Set(monthsKey, strconv.Itoa(r.Months))
	case !r.From.IsZero():
		words.Set(fromKey, r.From.Format(time.DateOnly))
		words.Set(toKey, r.To.Format(time.DateOnly))
	}
	if r.Against != "" {
		words.Set(againstKey, r.Against)
	}
	return words
}

// days returns the first and last day. Everything there is has none.
func (r Range) days(today time.Time) (from, to time.Time, ok bool) {
	switch {
	case r.Month != "":
		from, _ = time.Parse(monthLayout, r.Month)
		return from, from.AddDate(0, 1, -1), true
	case r.Year != "":
		from, _ = time.Parse(yearLayout, r.Year)
		return from, from.AddDate(1, 0, -1), true
	case r.Months > 0:
		return monthOf(today).AddDate(0, 1-r.Months, 0), today, true
	}
	return r.From, r.To, !r.From.IsZero()
}

func monthOf(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// step returns the time as long as this one before or after it. A time up to today counts its
// running month as a whole one, and stepping back to it returns to it.
func (r Range) step(by int, today time.Time) (Range, bool) {
	from, to, ok := r.days(today)
	if !ok {
		return r, false
	}
	out := Range{Against: r.Against}
	if r.Months > 0 {
		to = monthOf(today).AddDate(0, 1, -1)
	}
	switch months := monthsIn(from, to); {
	case r.Year != "":
		out.Year = from.AddDate(by, 0, 0).Format(yearLayout)
	case months == 0:
		length := int(to.Sub(from)/(24*time.Hour)) + 1
		out.From, out.To = from.AddDate(0, 0, by*length), to.AddDate(0, 0, by*length)
	default:
		first := from.AddDate(0, by*months, 0)
		switch {
		case first.Equal(monthOf(today).AddDate(0, 1-months, 0)):
			out.Months = months
		case months == 1:
			out.Month = first.Format(monthLayout)
		default:
			out.From, out.To = first, first.AddDate(0, months, -1)
		}
	}
	return out, true
}

// monthsIn counts the months from the first day of one to the last day of another, and is 0 for
// other days.
func monthsIn(from, to time.Time) int {
	after := to.AddDate(0, 0, 1)
	if from.Day() != 1 || after.Day() != 1 {
		return 0
	}
	return (after.Year()-from.Year())*12 + int(after.Month()) - int(from.Month())
}

// name says the time on a button.
func (r Range) name(ctx context.Context, today time.Time) string {
	from, to, ok := r.days(today)
	switch {
	case !ok:
		return i18n.T(ctx, "web.time.all")
	case r.Year != "":
		return r.Year
	case r.Month != "" || r.Months == 1:
		return Month(from)
	case r.Months > 1:
		return i18n.Plural(ctx, "web.time.months", float64(r.Months), i18n.Int("count", r.Months))
	}
	return daysText(ctx, from, to)
}

// daysText writes two days, with the year once when it is the same: "Dec 1 to Dec 7, 2026".
func daysText(ctx context.Context, from, to time.Time) string {
	first, last := from.Format("Jan 2, 2006"), to.Format("Jan 2, 2006")
	if first == last {
		return last
	}
	if from.Year() == to.Year() {
		first = from.Format("Jan 2")
	}
	return i18n.T(ctx, "web.time.range", i18n.Str("from", first), i18n.Str("to", last))
}

// setRange puts a time into the address in place of the one there, and closes the drawer.
func setRange(rc *router.Context, r Range) {
	rewrite(rc, func(words url.Values) {
		for _, key := range rangeKeys {
			words.Del(key)
		}
		if words.Get(OpenKey) == openTime {
			words.Del(OpenKey)
		}
		for key, values := range r.words() {
			words[key] = values
		}
	})
}

// rewrite changes several words of the address in one step, the way setWord changes one.
func rewrite(rc *router.Context, change func(words url.Values)) {
	at := rc.Location(rx.Untracked())
	words, _ := url.ParseQuery(at.RawQuery)
	change(words)
	rc.Navigate(strings.TrimSuffix(at.Path+"?"+words.Encode(), "?"), router.WithReplace(), router.WithScroll(false))
}
