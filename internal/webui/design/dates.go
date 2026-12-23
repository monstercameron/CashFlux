// SPDX-License-Identifier: MIT

package design

import (
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// tongue is how a language writes days. The words of a layout are those of time.Format, so that a page says
// "Jan 2" and gets "2 ene".
type tongue struct {
	// months and days are the names in full, from January and Sunday. short are the ones for a small place.
	months, shortMonths, days, shortDays []string
	// article stands before a day in a sentence, with the space after it.
	article string
	// layouts says how the language orders the parts of an English layout.
	layouts map[string]string
}

// The layouts of all days the app writes.
const (
	DayShort     = "Jan 2"
	DayFull      = "Jan 2, 2006"
	DayLong      = "January 2, 2006"
	DayWeekday   = "Mon, Jan 2"
	DayInWeek    = "Monday"
	DayAndWeek   = "Monday, January 2"
	MonthFull    = "January 2006"
	MonthName    = "January"
	MonthShort   = "Jan"
	MonthAndYear = "Jan 2006"
	TimeOfDay    = "3:04 PM"
)

var tongues = map[string]*tongue{
	"es": {
		article:     "el ",
		months:      strings.Fields("enero febrero marzo abril mayo junio julio agosto septiembre octubre noviembre diciembre"),
		shortMonths: strings.Fields("ene feb mar abr may jun jul ago sept oct nov dic"),
		days:        strings.Fields("domingo lunes martes miércoles jueves viernes sábado"),
		shortDays:   strings.Fields("dom lun mar mié jue vie sáb"),
		layouts: map[string]string{
			DayShort: "D mon", DayFull: "D mon Y", DayLong: "D de month de Y", DayWeekday: "wd, D mon", DayInWeek: "week",
			DayAndWeek: "week, D de month", MonthFull: "month de Y", MonthName: "month", MonthShort: "mon", MonthAndYear: "mon Y",
			TimeOfDay: "H:M",
		},
	},
}

// tongueNow is the language of the app. There is one for the whole program: a window has one reader.
var tongueNow atomic.Value

// SetLanguage sets the language days are written in, and what the kernel says.
func SetLanguage(tag string) { tongueNow.Store(tag) }

// Language is the one SetLanguage was given last, or English.
func Language() string {
	if tag, ok := tongueNow.Load().(string); ok {
		return tag
	}
	return "en"
}

// DateText writes a day in the language of the app. layout is one of the above, in English. A language without
// names of its own has the English ones.
func DateText(day time.Time, layout string) string {
	now := tongues[Language()]
	if now == nil {
		return day.Format(layout)
	}
	return now.write(day, layout)
}

// DaySaid is DateText for a day in a sentence: "el 3 abr" in Spanish, "Apr 3" in English.
func DaySaid(day time.Time, layout string) string {
	if now := tongues[Language()]; now != nil {
		return now.article + now.write(day, layout)
	}
	return day.Format(layout)
}

func (l *tongue) write(day time.Time, layout string) string {
	order, ok := l.layouts[layout]
	if !ok {
		return day.Format(layout)
	}
	month, week := day.Month()-1, day.Weekday()
	return strings.NewReplacer(
		"month", l.months[month], "mon", l.shortMonths[month], "week", l.days[week], "wd", l.shortDays[week],
		"D", strconv.Itoa(day.Day()), "Y", strconv.Itoa(day.Year()), "H", strconv.Itoa(day.Hour()), "M", day.Format("04"),
	).Replace(order)
}
