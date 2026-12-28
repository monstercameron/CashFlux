// SPDX-License-Identifier: MIT

package duedate

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// This file is what the package understands in Spanish, beside English: "ayer", "el viernes", "4 de marzo",
// "en 3 días", "la próxima semana", "cada mes" and "todos los lunes". It keeps the rule of the package: what
// can mean something else stays in the title. "El viernes pasado" and "el próximo viernes" are such words,
// because people disagree about them, and so is "mañana" when it is the morning.

// spanishDays are the words that name a day by themselves, the longest first, with the days from today.
var spanishDays = []struct {
	words []string
	ahead int
}{
	{[]string{"antes", "de", "ayer"}, -2}, {[]string{"pasado", "mañana"}, 2}, {[]string{"pasado", "manana"}, 2},
	{[]string{"anteayer"}, -2}, {[]string{"antier"}, -2},
	{[]string{"hoy"}, 0}, {[]string{"ayer"}, -1}, {[]string{"mañana"}, 1}, {[]string{"manana"}, 1},
}

var spanishWeekdays = map[string]time.Weekday{
	"domingo": time.Sunday, "lunes": time.Monday, "martes": time.Tuesday,
	"miércoles": time.Wednesday, "miercoles": time.Wednesday, "jueves": time.Thursday,
	"viernes": time.Friday, "sábado": time.Saturday, "sabado": time.Saturday,
}

// spanishMonths are the names and short forms that English does not have.
var spanishMonths = map[string]time.Month{
	"enero": time.January, "ene": time.January, "febrero": time.February, "marzo": time.March,
	"abril": time.April, "abr": time.April, "mayo": time.May, "junio": time.June, "julio": time.July,
	"agosto": time.August, "ago": time.August, "septiembre": time.September, "setiembre": time.September,
	"octubre": time.October, "noviembre": time.November, "diciembre": time.December, "dic": time.December,
}

// spanishUnits are the spans of time, by what "cada" makes of them.
var spanishUnits = map[string]domain.RecurringCadence{
	"día": domain.CadenceDaily, "días": domain.CadenceDaily, "dia": domain.CadenceDaily, "dias": domain.CadenceDaily,
	"semana": domain.CadenceWeekly, "semanas": domain.CadenceWeekly, "mes": domain.CadenceMonthly, "meses": domain.CadenceMonthly,
	"trimestre": domain.CadenceQuarterly, "trimestres": domain.CadenceQuarterly, "año": domain.CadenceYearly, "años": domain.CadenceYearly,
}

// spanishLeads only lead to a day, so they go with it: "antes del viernes", "para el 4 de marzo".
var spanishLeads = []string{"el", "la", "los", "las", "para", "antes", "del", "desde", "hasta"}

// monthNames are the words that p takes for a month.
func (h How) monthNames() map[string]time.Month {
	if !h.Spanish {
		return months
	}
	all := maps.Clone(months)
	maps.Copy(all, spanishMonths)
	return all
}

// takeSpanishCadence lifts "cada mes", "cada 2 semanas", "todos los meses" and "cada viernes". The weekday
// stays, because it is the first day as well.
func (p *parser) takeSpanishCadence() domain.RecurringCadence {
	for i := range p.low {
		at := i + 1
		switch {
		case p.word(i) == "cada":
		case p.word(i) == "todos" && p.word(at) == "los", p.word(i) == "todas" && p.word(at) == "las":
			at++
		default:
			continue
		}
		n, counted := spanishCount(p.word(at))
		if counted {
			at++
		} else {
			n = 1
		}
		if c, ok := everyFew(n, spanishUnits[p.word(at)]); ok {
			p.take(i, at+1)
			return c
		}
		if _, ok := spanishWeekdays[p.word(at)]; ok && !counted {
			p.take(i, at)
			return domain.CadenceWeekly
		}
	}
	return ""
}

// spanishCount reads "3" and "una".
func spanishCount(word string) (int, bool) {
	if n, ok := map[string]int{"un": 1, "una": 1, "dos": 2, "tres": 3}[word]; ok {
		return n, true
	}
	n, err := strconv.Atoi(word)
	return n, err == nil && n > 0
}

// trySpanish reads the first day that is said in Spanish.
func (p *parser) trySpanish() (time.Time, bool) {
	if !p.how.Spanish {
		return time.Time{}, false
	}
	return p.firstOf(p.spanishDay, p.spanishSpan, p.spanishNext, p.spanishWeekday)
}

// trySpanishMonthDay reads "4 de marzo", before English makes "marzo 9" of "4 de marzo 9 Café".
func (p *parser) trySpanishMonthDay() (time.Time, bool) {
	if !p.how.Spanish {
		return time.Time{}, false
	}
	return p.firstOf(p.spanishMonthDay)
}

// firstOf lifts the first phrase that one of the rules reads. A rule says how many words it took.
func (p *parser) firstOf(rules ...func(int) (time.Time, int)) (time.Time, bool) {
	for _, rule := range rules {
		for i := range p.low {
			if day, words := rule(i); words > 0 {
				p.take(i, i+words)
				return day, true
			}
		}
	}
	return time.Time{}, false
}

// spanishMonthDay reads "4 de marzo" and "4 de marzo de 2027". Without "de" the English rule reads it.
func (p *parser) spanishMonthDay(i int) (time.Time, int) {
	month, named := p.how.monthNames()[p.word(i+2)]
	day, numbered := ordinal(p.word(i))
	if !named || !numbered || p.word(i+1) != "de" {
		return time.Time{}, 0
	}
	if of := p.word(i + 3); of == "de" || of == "del" {
		if year, err := strconv.Atoi(p.word(i + 4)); err == nil && year >= 1900 && year < 2200 {
			if t, ok := p.date(year, month, day); ok {
				return t, 5
			}
			return time.Time{}, 0
		}
	}
	if t, ok := p.monthDay(month, day); ok {
		return t, 3
	}
	return time.Time{}, 0
}

// spanishDay reads "ayer" and the like. "Por la mañana" and "esta mañana" are a time of the day.
func (p *parser) spanishDay(i int) (time.Time, int) {
	for _, said := range spanishDays {
		if !p.says(i, said.words...) || said.ahead == 1 && slices.Contains([]string{"la", "las", "esta", "de", "por"}, p.word(i-1)) {
			continue
		}
		return p.now.AddDate(0, 0, said.ahead), len(said.words)
	}
	return time.Time{}, 0
}

// says reports whether these words begin at i and are still free.
func (p *parser) says(i int, words ...string) bool {
	for n, word := range words {
		if p.word(i+n) != word {
			return false
		}
	}
	return true
}

// spanishSpan reads "en 3 días" and "dentro de una semana".
func (p *parser) spanishSpan(i int) (time.Time, int) {
	at := i + 1
	if p.says(i, "dentro", "de") {
		at++
	} else if p.word(i) != "en" {
		return time.Time{}, 0
	}
	n, counted := spanishCount(p.word(at))
	if !counted {
		return time.Time{}, 0
	}
	if day, ok := p.after(n, spanishUnits[p.word(at+1)]); ok {
		return day, at + 2 - i
	}
	return time.Time{}, 0
}

// spanishNext reads "próxima semana", "próximo mes" and "mes que viene".
func (p *parser) spanishNext(i int) (time.Time, int) {
	unit, words := i, 3
	if slices.Contains([]string{"próximo", "próxima", "proximo", "proxima"}, p.word(i)) {
		unit, words = i+1, 2
	} else if !p.says(i+1, "que", "viene") {
		return time.Time{}, 0
	}
	if slices.Contains([]string{"semana", "mes", "año"}, p.word(unit)) {
		if day, ok := p.after(1, spanishUnits[p.word(unit)]); ok {
			return day, words
		}
	}
	return time.Time{}, 0
}

// after is the day n units of time from today. A number that leads beyond the years of a household is a
// slip of the hand, and its words stay in the title.
func (p *parser) after(n int, unit domain.RecurringCadence) (day time.Time, ok bool) {
	if n > 100_000 {
		return time.Time{}, false
	}
	switch unit {
	case domain.CadenceDaily:
		day = p.now.AddDate(0, 0, n)
	case domain.CadenceWeekly:
		day = p.now.AddDate(0, 0, 7*n)
	case domain.CadenceMonthly:
		day = dateutil.AddMonthsClamped(p.now, n)
	case domain.CadenceYearly:
		day = dateutil.AddMonthsClamped(p.now, 12*n)
	default:
		return time.Time{}, false
	}
	return day, !dateutil.Mistyped(day)
}

// spanishWeekday reads "viernes" and "este viernes" as the English rule reads "friday". "Los viernes" is a
// habit, and with "pasado", "próximo" or "que viene" people mean different days.
func (p *parser) spanishWeekday(i int) (time.Time, int) {
	weekday, ok := spanishWeekdays[p.word(i)]
	before, behind := p.word(i-1), p.word(i+1)
	if !ok || before == "los" || strings.HasPrefix(before, "próxim") || strings.HasPrefix(before, "proxim") || strings.HasPrefix(before, "pasad") ||
		behind == "pasado" || behind == "próximo" || behind == "proximo" || p.says(i+1, "que", "viene") {
		return time.Time{}, 0
	}
	ahead := (int(weekday) - int(p.now.Weekday()) + 7) % 7
	if p.past && ahead > 0 {
		ahead -= 7
	}
	return p.now.AddDate(0, 0, ahead), 1
}

// dropSpanishLeads takes the words off the title that led to a day, from the day backwards: "para el viernes",
// and the "de" between a day and its repeat in "el 1 de marzo de cada año".
func (p *parser) dropSpanishLeads(keep []bool) {
	for i := len(keep) - 2; i >= 0; i-- {
		if !keep[i] || keep[i+1] {
			continue
		}
		between := p.low[i] == "de" && i > 0 && p.consumed[i-1]
		if between || slices.Contains(spanishLeads, p.low[i]) || p.low[i] == "este" {
			keep[i] = false
		}
	}
}
