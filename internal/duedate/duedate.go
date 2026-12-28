// SPDX-License-Identifier: MIT

// Package duedate reads a due date, a repeat cadence, and a clean title out of a
// sentence a person typed — "pay rent friday", "every month on the 1st review
// subscriptions", "call the bank in 3 days" (SM-14).
//
// It is the FREE tier of task quick-add: a small, explicit grammar that needs no
// API key and never leaves the device. The model is only worth asking about the
// phrasings this cannot read, which is the same split internal/nlfilter uses for
// transaction search — and the reason the feature still works for someone who has
// configured no provider at all.
//
// Two properties matter more than breadth of grammar:
//
//   - It never guesses. A phrase it does not recognize is left in the title,
//     where the user can see it, rather than silently resolved to a wrong date.
//   - The words it consumed are reported (Matched), so the UI can show what it
//     read instead of asking for trust.
//
// Pure Go, no syscall/js; the clock is a parameter, so results are deterministic
// and unit-tested on native Go.
package duedate

import (
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// Draft is the parse result.
type Draft struct {
	// Title is the sentence with the date and repeat phrases lifted out. It keeps
	// the user's own words and capitalization; only the consumed phrases and any
	// preposition left dangling by them are removed.
	Title string
	// Due is the resolved date at midnight in now's location, or the zero time
	// when the sentence named no date.
	Due time.Time
	// Cadence is the repeat the sentence asked for, or "" for a one-shot.
	Cadence domain.RecurringCadence
	// Matched is the phrase (in the user's words) that produced Due/Cadence, so
	// the UI can show what was read. Empty when nothing was recognized.
	Matched string
	// Kept says for each word of the sentence whether it is still in Title.
	Kept []bool
}

// IsMonth reports whether a word is the name of a month, or its first letters.
func (h How) IsMonth(word string) bool {
	_, is := h.monthNames()[strings.ToLower(strings.TrimFunc(word, isTrailingPunct))]
	return is
}

// Found reports whether anything at all was recognized.
func (d Draft) Found() bool { return !d.Due.IsZero() || d.Cadence != "" }

// weekdays maps the day names and their common short forms onto time.Weekday.
var weekdays = map[string]time.Weekday{
	"sunday": time.Sunday, "sun": time.Sunday,
	"monday": time.Monday, "mon": time.Monday,
	"tuesday": time.Tuesday, "tue": time.Tuesday, "tues": time.Tuesday,
	"wednesday": time.Wednesday, "wed": time.Wednesday,
	"thursday": time.Thursday, "thu": time.Thursday, "thur": time.Thursday, "thurs": time.Thursday,
	"friday": time.Friday, "fri": time.Friday,
	"saturday": time.Saturday, "sat": time.Saturday,
}

// months maps month names and their three-letter forms onto time.Month.
var months = map[string]time.Month{
	"january": time.January, "jan": time.January,
	"february": time.February, "feb": time.February,
	"march": time.March, "mar": time.March,
	"april": time.April, "apr": time.April,
	"may":  time.May,
	"june": time.June, "jun": time.June,
	"july": time.July, "jul": time.July,
	"august": time.August, "aug": time.August,
	"september": time.September, "sep": time.September, "sept": time.September,
	"october": time.October, "oct": time.October,
	"november": time.November, "nov": time.November,
	"december": time.December, "dec": time.December,
}

// bareCadences are the single words that name a repeat outright.
var bareCadences = map[string]domain.RecurringCadence{
	"daily": domain.CadenceDaily, "weekly": domain.CadenceWeekly,
	"biweekly": domain.CadenceBiweekly, "fortnightly": domain.CadenceBiweekly,
	"semimonthly": domain.CadenceSemimonthly, "monthly": domain.CadenceMonthly,
	"quarterly": domain.CadenceQuarterly, "yearly": domain.CadenceYearly,
	"annually": domain.CadenceYearly, "annual": domain.CadenceYearly,
}

// unitCadences maps a bare time unit to the cadence "every <unit>" means.
var unitCadences = map[string]domain.RecurringCadence{
	"day": domain.CadenceDaily, "days": domain.CadenceDaily,
	"week": domain.CadenceWeekly, "weeks": domain.CadenceWeekly,
	"month": domain.CadenceMonthly, "months": domain.CadenceMonthly,
	"quarter": domain.CadenceQuarterly, "quarters": domain.CadenceQuarterly,
	"year": domain.CadenceYearly, "years": domain.CadenceYearly,
}

// fillers are words that only ever glued a date phrase to the rest of a sentence.
// They are dropped ONLY when they sit directly against something consumed, so
// "pay the bill" keeps its "the" and "pay rent on friday" loses its "on".
var fillers = map[string]bool{
	"on": true, "by": true, "due": true, "at": true, "before": true,
	"this": true, "the": true, "of": true, "starting": true, "start": true,
}

// parser holds one parse in progress: the original words, their lower-cased
// forms, and which have been consumed.
type parser struct {
	orig     []string
	low      []string
	consumed []bool
	now      time.Time
	// past takes a day without a year or week as one that has been.
	past bool
	how  How
}

// Order is which number of a day such as 3/4 comes first.
type Order int

// The orders.
const (
	MonthFirst Order = iota // 3/4 is March 4
	DayFirst                // 3/4 is April 3
	EitherWay               // nobody can say, so only 15/3 and 3/15 are days
)

// How is the way somebody writes days. The zero value is the usual one in English.
type How struct {
	Order Order
	// WeekStart is the first day of the week of the household, for "next friday".
	WeekStart time.Weekday
	// Spanish adds the Spanish words to the English ones.
	Spanish bool
}

// Parse reads s against now (its date and location are the reference point) and
// returns the draft. A sentence with no recognizable date and no repeat comes
// back with the title equal to the trimmed input, which is exactly what a caller
// should put in the title field.
func Parse(s string, now time.Time) Draft { return How{}.Parse(s, now) }

// Parse is the function Parse for somebody who writes days in this way.
func (h How) Parse(s string, now time.Time) Draft { return h.parse(s, now, false) }

// ParsePast reads s as Parse does, but as something that has happened: "friday" is the last one,
// today included, "dec 5" and "the 3rd" are the last days of that name, and nothing repeats. Only
// "tomorrow", "next friday", "in 3 days" and a date with its year can lie ahead.
func ParsePast(s string, now time.Time) Draft { return How{}.ParsePast(s, now) }

// ParsePast is the function ParsePast for somebody who writes days in this way.
func (h How) ParsePast(s string, now time.Time) Draft { return h.parse(s, now, true) }

func (h How) parse(s string, now time.Time, past bool) Draft {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return Draft{}
	}
	p := &parser{
		orig:     fields,
		low:      make([]string, len(fields)),
		consumed: make([]bool, len(fields)),
		now:      dayOf(now),
		past:     past,
		how:      h,
	}
	for i, f := range fields {
		p.low[i] = strings.ToLower(strings.TrimFunc(f, isTrailingPunct))
	}

	var cadence domain.RecurringCadence
	if !past {
		cadence = p.takeCadence()
		if cadence == "" && h.Spanish {
			cadence = p.takeSpanishCadence()
		}
	}
	due, ok := p.takeDate()
	// A repeat with no start date starts at its first occurrence from today, so
	// "every month" lands on a real date rather than an empty due field.
	if !ok && cadence != "" {
		due, ok = cadence.Next(p.now), true
	}

	d := Draft{Cadence: cadence}
	if ok {
		d.Due = due
	}
	d.Matched = p.matchedPhrase()
	d.Title, d.Kept = p.title()
	if d.Title == "" {
		// Everything was a date phrase. Better to hand back the user's words than
		// an empty task the UI would have to reject.
		d.Title = strings.TrimSpace(s)
	}
	return d
}

// take marks a span consumed.
func (p *parser) take(from, to int) {
	for i := from; i < to && i < len(p.consumed); i++ {
		p.consumed[i] = true
	}
}

// free reports whether index i exists and is still unconsumed.
func (p *parser) free(i int) bool { return i >= 0 && i < len(p.low) && !p.consumed[i] }

// word returns the lower-cased token at i, or "" when out of range/consumed.
func (p *parser) word(i int) string {
	if !p.free(i) {
		return ""
	}
	return p.low[i]
}

// takeCadence lifts a repeat phrase: a bare cadence word ("weekly"), "every
// <unit>", "every <n> <unit>", or "every <weekday>". It does NOT consume the
// weekday in the last form — that is also the start date, and takeDate reads it.
func (p *parser) takeCadence() domain.RecurringCadence {
	for i := range p.low {
		if !p.free(i) {
			continue
		}
		if c, ok := bareCadences[p.low[i]]; ok {
			p.take(i, i+1)
			return c
		}
		if p.low[i] != "every" && p.low[i] != "each" {
			continue
		}
		// "every other week", "every other friday", "every 2 weeks", "every 3 months"
		n, err := strconv.Atoi(p.word(i + 1))
		if p.word(i+1) == "other" {
			n, err = 2, nil
			if _, ok := weekdays[p.word(i+2)]; ok {
				p.take(i, i+2)
				return domain.CadenceBiweekly
			}
		}
		if err == nil {
			if c, ok := everyFew(n, unitCadences[p.word(i+2)]); ok {
				p.take(i, i+3)
				return c
			}
			continue
		}
		// "every month"
		if c, ok := unitCadences[p.word(i+1)]; ok {
			p.take(i, i+2)
			return c
		}
		// "every friday" — weekly, and the weekday still dates the first one.
		if _, ok := weekdays[p.word(i+1)]; ok {
			p.take(i, i+1)
			return domain.CadenceWeekly
		}
	}
	return ""
}

// everyFew names the cadence that comes every n units. Most have none, such as every three
// weeks; those words stay in the title instead of becoming a different repeat.
func everyFew(n int, unit domain.RecurringCadence) (domain.RecurringCadence, bool) {
	if n == 1 && unit != "" {
		return unit, true
	}
	c, ok := map[domain.RecurringCadence]map[int]domain.RecurringCadence{
		domain.CadenceDaily:     {7: domain.CadenceWeekly, 14: domain.CadenceBiweekly},
		domain.CadenceWeekly:    {2: domain.CadenceBiweekly},
		domain.CadenceMonthly:   {3: domain.CadenceQuarterly, 12: domain.CadenceYearly},
		domain.CadenceQuarterly: {4: domain.CadenceYearly},
	}[unit][n]
	return c, ok
}

// takeDate lifts the first date phrase it recognizes, most specific form first so
// "jan 5" is never read as the bare ordinal "5".
func (p *parser) takeDate() (time.Time, bool) {
	for _, try := range []func() (time.Time, bool){
		p.tryISO, p.trySlash, p.trySpanishMonthDay, p.tryMonthDay, p.trySpanish, p.tryRelativeWord,
		p.tryInN, p.tryNextUnit, p.tryWeekday, p.tryOrdinal,
	} {
		if d, ok := try(); ok {
			return d, true
		}
	}
	return time.Time{}, false
}

// tryISO reads 2026-08-20.
func (p *parser) tryISO() (time.Time, bool) {
	for i := range p.low {
		if !p.free(i) || len(p.low[i]) != 10 {
			continue
		}
		t, err := time.ParseInLocation("2006-01-02", p.low[i], p.now.Location())
		if err != nil {
			continue
		}
		p.take(i, i+1)
		return t, true
	}
	return time.Time{}, false
}

// monthAndDay says which of the two numbers of 8/20 is the month. It gives none when that is not clear.
func (h How) monthAndDay(a, b int) (month, day int, ok bool) {
	switch {
	case h.Order == DayFirst, h.Order == EitherWay && a > 12:
		a, b = b, a
	case h.Order == EitherWay && a != b && b <= 12:
		return 0, 0, false
	}
	return a, b, a >= 1 && a <= 12 && b >= 1 && b <= 31
}

// trySlash reads 8/20 and 8/20/2026 (and the two-digit year form), in the order that the person writes.
func (p *parser) trySlash() (time.Time, bool) {
	for i := range p.low {
		if !p.free(i) || !strings.Contains(p.low[i], "/") {
			continue
		}
		parts := strings.Split(p.low[i], "/")
		if len(parts) < 2 || len(parts) > 3 {
			continue
		}
		a, err1 := strconv.Atoi(parts[0])
		b, err2 := strconv.Atoi(parts[1])
		m, d, ok := p.how.monthAndDay(a, b)
		if err1 != nil || err2 != nil || !ok {
			continue
		}
		year := p.now.Year()
		if len(parts) == 3 {
			y, err := strconv.Atoi(parts[2])
			if err != nil {
				continue
			}
			if y < 100 {
				y += 2000
			}
			year = y
		}
		t, ok := p.date(year, time.Month(m), d)
		if len(parts) == 2 {
			t, ok = p.monthDay(time.Month(m), d)
		}
		if !ok {
			continue
		}
		p.take(i, i+1)
		return t, true
	}
	return time.Time{}, false
}

// tryMonthDay reads "jan 5", "january 5th", "jan 5 2025", and the reversed "5 jan". Between the two may
// be a word when the day has its ending: "the 5th of january" and "january the 5th".
func (p *parser) tryMonthDay() (time.Time, bool) {
	months := p.how.monthNames()
	for i := range p.low {
		if !p.free(i) {
			continue
		}
		name, day, next := p.low[i], p.word(i+1), i+2
		if last := p.word(i + 2); day == "of" && hasOrdinalSuffix(name) || day == "the" && hasOrdinalSuffix(last) {
			day, next = last, i+3
		}
		if _, ok := months[name]; !ok {
			name, day = day, name // "5 jan"
		}
		if m, ok := months[name]; ok {
			if t, end, ok := p.monthDayYear(next, m, day); ok {
				p.take(i, end)
				return t, true
			}
		}
	}
	return time.Time{}, false
}

// besideMonth reports whether the day at i is said with a month. When it was not read as that, it is no
// day of that month, and not one of another month either: "june 31st".
func (p *parser) besideMonth(i int) bool {
	before, after := i-1, i+1
	if p.word(before) == "the" {
		before--
	}
	if p.word(after) == "of" {
		after++
	}
	return p.how.IsMonth(p.word(before)) || p.how.IsMonth(p.word(after))
}

// monthDayYear reads a month and a day, and the year at next, the word after them, when it is there:
// "jan 5 2025" is that day and no other. It returns the end of what it read.
func (p *parser) monthDayYear(next int, m time.Month, day string) (time.Time, int, bool) {
	d, ok := ordinal(day)
	if !ok {
		return time.Time{}, 0, false
	}
	if year, err := strconv.Atoi(p.word(next)); err == nil && year >= 1900 && year < 2200 {
		t, ok := p.date(year, m, d)
		return t, next + 1, ok
	}
	t, ok := p.monthDay(m, d)
	return t, next, ok
}

// date is a day that exists: 30 February does not become 2 March.
func (p *parser) date(year int, m time.Month, day int) (time.Time, bool) {
	t := time.Date(year, m, day, 0, 0, 0, 0, p.now.Location())
	return t, t.Day() == day
}

// monthDay finds the next time a month has a day, today included: "jan 5" said in December
// means the January coming, and "feb 29" the next leap year. In the past it is the last time.
func (p *parser) monthDay(m time.Month, day int) (time.Time, bool) {
	for years := range 9 {
		if p.past {
			years = -years
		}
		if t, ok := p.date(p.now.Year()+years, m, day); ok && p.fits(t) {
			return t, true
		}
	}
	return time.Time{}, false
}

// fits reports whether a day lies in the direction that is asked for. Today always does.
func (p *parser) fits(t time.Time) bool {
	if p.past {
		return !t.After(p.now)
	}
	return !t.Before(p.now)
}

// tryRelativeWord reads today / tonight / tomorrow / yesterday.
func (p *parser) tryRelativeWord() (time.Time, bool) {
	for i := range p.low {
		if !p.free(i) {
			continue
		}
		switch p.low[i] {
		case "today", "tonight":
			p.take(i, i+1)
			return p.now, true
		case "tomorrow", "tmrw":
			p.take(i, i+1)
			return p.now.AddDate(0, 0, 1), true
		case "yesterday":
			p.take(i, i+1)
			return p.now.AddDate(0, 0, -1), true
		}
	}
	return time.Time{}, false
}

// tryInN reads "in 3 days" / "in 2 weeks" / "in a month".
func (p *parser) tryInN() (time.Time, bool) {
	for i := range p.low {
		if !p.free(i) || p.low[i] != "in" {
			continue
		}
		n, ok := 0, false
		if v, err := strconv.Atoi(p.word(i + 1)); err == nil && v > 0 {
			n, ok = v, true
		} else if w := p.word(i + 1); w == "a" || w == "an" || w == "one" {
			n, ok = 1, true
		}
		if !ok {
			continue
		}
		switch p.word(i + 2) {
		case "day", "days":
			p.take(i, i+3)
			return p.now.AddDate(0, 0, n), true
		case "week", "weeks":
			p.take(i, i+3)
			return p.now.AddDate(0, 0, 7*n), true
		case "month", "months":
			p.take(i, i+3)
			return dateutil.AddMonthsClamped(p.now, n), true
		case "year", "years":
			p.take(i, i+3)
			return dateutil.AddMonthsClamped(p.now, 12*n), true
		}
	}
	return time.Time{}, false
}

// tryNextUnit reads "next week" / "next month" / "next year".
func (p *parser) tryNextUnit() (time.Time, bool) {
	for i := range p.low {
		if !p.free(i) || p.low[i] != "next" {
			continue
		}
		switch p.word(i + 1) {
		case "week":
			p.take(i, i+2)
			return p.now.AddDate(0, 0, 7), true
		case "month":
			p.take(i, i+2)
			return dateutil.AddMonthsClamped(p.now, 1), true
		case "year":
			p.take(i, i+2)
			return dateutil.AddMonthsClamped(p.now, 12), true
		}
	}
	return time.Time{}, false
}

// tryWeekday reads "friday", "this friday", and "next friday".
//
// A bare weekday means the SOONEST one, today included: someone typing "pay rent
// friday" on a Friday means today, and pushing it a week would quietly make the
// task late. "next friday" is the one in the week after this one, by the first day
// of the week of the household: tomorrow, on the last day of a week, for "next" its
// first day. That is how people say it, and it is never the friday of this week.
func (p *parser) tryWeekday() (time.Time, bool) {
	for i := range p.low {
		if !p.free(i) {
			continue
		}
		wd, ok := weekdays[p.low[i]]
		if !ok {
			continue
		}
		nextWeek := false
		from := i
		if j := i - 1; p.free(j) {
			switch p.low[j] {
			case "next":
				nextWeek, from = true, j
			case "this", "on", "by", "coming":
				from = j
			}
		}
		delta := (int(wd) - int(p.now.Weekday()) + 7) % 7
		p.take(from, i+1)
		if nextWeek {
			into := (int(wd) - int(p.how.WeekStart) + 7) % 7
			return dateutil.WeekStart(p.now, p.how.WeekStart).AddDate(0, 0, 7+into), true
		}
		if p.past && delta > 0 {
			delta -= 7
		}
		return p.now.AddDate(0, 0, delta), true
	}
	return time.Time{}, false
}

// tryOrdinal reads a bare day-of-month: "the 15th", "on the 1st".
//
// It requires the ordinal SUFFIX (15th, not 15). A bare number in a task sentence
// is far more often an amount or a count than a day, and guessing there produces
// exactly the silent wrong date this package refuses to make.
func (p *parser) tryOrdinal() (time.Time, bool) {
	for i := range p.low {
		if !p.free(i) || !hasOrdinalSuffix(p.low[i]) || p.besideMonth(i) {
			continue
		}
		d, ok := ordinal(p.low[i])
		if !ok || d < 1 || d > 31 {
			continue
		}
		from := i
		if j := i - 1; p.free(j) && (p.low[j] == "the" || p.low[j] == "on") {
			from = j
			if k := j - 1; p.free(k) && p.low[k] == "on" {
				from = k
			}
		}
		// The next month that has the day: "the 31st" said in April is 31 May. In the past the last one.
		step := 1
		if p.past {
			step = -1
		}
		first := time.Date(p.now.Year(), p.now.Month(), 1, 0, 0, 0, 0, p.now.Location())
		t, ok := p.date(first.Year(), first.Month(), d)
		for !ok || !p.fits(t) {
			first = first.AddDate(0, step, 0)
			t, ok = p.date(first.Year(), first.Month(), d)
		}
		p.take(from, i+1)
		return t, true
	}
	return time.Time{}, false
}

// matchedPhrase renders the consumed words, in order, in the user's own spelling.
func (p *parser) matchedPhrase() string {
	var out []string
	for i, c := range p.consumed {
		if c {
			out = append(out, p.orig[i])
		}
	}
	return strings.Join(out, " ")
}

// title rebuilds the sentence from the unconsumed words, dropping any filler left
// stranded against a consumed span (the "on" in "pay rent on friday"), and says which words it kept.
func (p *parser) title() (string, []bool) {
	keep := make([]bool, len(p.orig))
	for i := range p.orig {
		keep[i] = !p.consumed[i]
	}
	for i := range p.orig {
		if !keep[i] || !fillers[p.low[i]] {
			continue
		}
		if (i > 0 && p.consumed[i-1]) || (i+1 < len(p.consumed) && p.consumed[i+1]) {
			keep[i] = false
		}
	}
	if p.how.Spanish {
		p.dropSpanishLeads(keep)
	}
	var out []string
	for i, k := range keep {
		if k {
			out = append(out, p.orig[i])
		}
	}
	return strings.TrimSpace(strings.TrimRight(strings.Join(out, " "), " ,;:-")), keep
}

// ordinal parses "5", "5th", "1st", "22nd" into a day number.
func ordinal(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	digits := strings.TrimRightFunc(s, func(r rune) bool { return !unicode.IsDigit(r) })
	suffix := s[len(digits):]
	if suffix != "" && suffix != "st" && suffix != "nd" && suffix != "rd" && suffix != "th" {
		return 0, false
	}
	n, err := strconv.Atoi(digits)
	if err != nil || n < 1 || n > 31 {
		return 0, false
	}
	return n, true
}

// hasOrdinalSuffix reports whether s ends in an ordinal marker (15th, 1st).
func hasOrdinalSuffix(s string) bool {
	for _, suf := range []string{"st", "nd", "rd", "th"} {
		if strings.HasSuffix(s, suf) && len(s) > len(suf) && unicode.IsDigit(rune(s[len(s)-len(suf)-1])) {
			return true
		}
	}
	return false
}

// isTrailingPunct is the trim set for tokens; a token's meaning never depends on
// the comma or period stuck to it.
func isTrailingPunct(r rune) bool {
	return r == ',' || r == '.' || r == ';' || r == ':' || r == '!' || r == '?'
}

// dayOf strips the clock off a time, keeping its location.
func dayOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}
