// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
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
	DayShort   = "Jan 2"
	DayFull    = "Jan 2, 2006"
	DayLong    = "January 2, 2006"
	DayWeekday = "Mon, Jan 2"
	DayInWeek  = "Monday"
	// dayInWeekShort is the weekday before a day that is written in the style of the person.
	dayInWeekShort = "Mon"
	DayAndWeek     = "Monday, January 2"
	MonthFull      = "January 2006"
	MonthName      = "January"
	MonthShort     = "Jan"
	MonthAndYear   = "Jan 2006"
	TimeOfDay      = "3:04 PM"
)

var tongues = map[string]*tongue{
	"es": {
		article:     "el ",
		months:      strings.Fields("enero febrero marzo abril mayo junio julio agosto septiembre octubre noviembre diciembre"),
		shortMonths: strings.Fields("ene feb mar abr may jun jul ago sept oct nov dic"),
		days:        strings.Fields("domingo lunes martes miércoles jueves viernes sábado"),
		shortDays:   strings.Fields("dom lun mar mié jue vie sáb"),
		layouts: map[string]string{
			DayShort: "D mon", DayFull: "D mon Y", DayLong: "D de month de Y", DayWeekday: "wd, D mon", DayInWeek: "week", dayInWeekShort: "wd",
			DayAndWeek: "week, D de month", MonthFull: "month de Y", MonthName: "month", MonthShort: "mon", MonthAndYear: "mon Y",
			TimeOfDay: "H:M",
		},
	},
}

// tongueNow is the language of the app. There is one for the whole program: a window has one reader.
var tongueNow atomic.Value

// styleNow is how the person who uses the app wants a day of the month written.
var styleNow atomic.Value

// SetDates sets the style days of the month are written in from now on.
func SetDates(style settings.DateStyle) { styleNow.Store(style) }

// Dates is the style SetDates was given last, or the one with the name of the month.
func Dates() settings.DateStyle {
	if style, ok := styleNow.Load().(settings.DateStyle); ok {
		return style
	}
	return settings.DateLong
}

// Tongue is what the texts of the app are written in: the language and the style of days. A part that keeps a
// text it has written follows it, and writes the text again when either changes. The names of days and months
// change a moment before the other words, and what is written between the two is written again as well.
func Tongue(ctx context.Context) rx.Getter[string] {
	language := i18n.Locale(ctx)
	return func(t *rx.Track) string { return language(t) + " " + Language() + " " + string(Dates()) }
}

// Rewritten draws a part that keeps what it has written, such as an open record. It is drawn anew when what
// changes, and when the app writes in another language or another style of days.
func Rewritten(ctx context.Context, what rx.Getter[string], draw func(ctx context.Context) h.Node) h.Node {
	tongue := Tongue(ctx)
	return h.Key(func(t *rx.Track) string { return tongue(t) + "\x00" + what(t) }, func(ctx context.Context, _ string) h.Node { return draw(ctx) })
}

// LiveText is a text that write makes, such as the name of a month in a heading. It is written again when the app
// writes in another language or another style of days.
func LiveText(ctx context.Context, write func() string) kit.Text {
	tongue := Tongue(ctx)
	return kit.Fn(func(t *rx.Track) string {
		tongue(t)
		return write()
	})
}

// ChangeTongue changes what the texts of the app are written in, and tells every part that follows it.
func ChangeTongue(ctx context.Context, tag string, dates settings.DateStyle) {
	SetLanguage(tag)
	SetDates(dates)
	i18n.SetLocale(ctx, tag)
}

// withTongue makes the language of ctx tell its followers also when only the style of days changed. Most texts
// follow the language without saying so, and all of them can have a day in them.
func withTongue(ctx context.Context) context.Context {
	always := func(string, string) bool { return false }
	return i18n.WithLocaleSignal(ctx, rx.NewEqual(i18n.Locale(ctx)(rx.Untracked()), always))
}

// SetLanguage sets the language days are written in, and what the kernel says.
func SetLanguage(tag string) { tongueNow.Store(tag) }

// Language is the one SetLanguage was given last, or English.
func Language() string {
	if tag, ok := tongueNow.Load().(string); ok {
		return tag
	}
	return "en"
}

var enMonths = [...]string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}
var enShortMonths = [...]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
var enDays = [...]string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
var enShortDays = [...]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}

func appendYear4(dst []byte, y int) []byte {
	if y >= 0 && y < 1000 {
		if y < 10 {
			dst = append(dst, "000"...)
		} else if y < 100 {
			dst = append(dst, "00"...)
		} else {
			dst = append(dst, '0')
		}
	}
	return strconv.AppendInt(dst, int64(y), 10)
}

func appendTwoDigits(dst []byte, n int) []byte {
	const digits = "0123456789"
	return append(dst, digits[(n/10)%10], digits[n%10])
}

func writeEnglish(day time.Time, layout string) string {
	var buf [32]byte
	b := buf[:0]
	switch layout {
	case DayShort:
		b = append(b, enShortMonths[day.Month()-1]...)
		b = append(b, ' ')
		b = strconv.AppendInt(b, int64(day.Day()), 10)
	case DayFull:
		b = append(b, enShortMonths[day.Month()-1]...)
		b = append(b, ' ')
		b = strconv.AppendInt(b, int64(day.Day()), 10)
		b = append(b, ',', ' ')
		b = appendYear4(b, day.Year())
	case DayLong:
		b = append(b, enMonths[day.Month()-1]...)
		b = append(b, ' ')
		b = strconv.AppendInt(b, int64(day.Day()), 10)
		b = append(b, ',', ' ')
		b = appendYear4(b, day.Year())
	case DayWeekday:
		b = append(b, enShortDays[day.Weekday()]...)
		b = append(b, ',', ' ')
		b = append(b, enShortMonths[day.Month()-1]...)
		b = append(b, ' ')
		b = strconv.AppendInt(b, int64(day.Day()), 10)
	case DayInWeek:
		return enDays[day.Weekday()]
	case DayAndWeek:
		b = append(b, enDays[day.Weekday()]...)
		b = append(b, ',', ' ')
		b = append(b, enMonths[day.Month()-1]...)
		b = append(b, ' ')
		b = strconv.AppendInt(b, int64(day.Day()), 10)
	case MonthFull:
		b = append(b, enMonths[day.Month()-1]...)
		b = append(b, ' ')
		b = appendYear4(b, day.Year())
	case MonthName:
		return enMonths[day.Month()-1]
	case MonthShort:
		return enShortMonths[day.Month()-1]
	case MonthAndYear:
		b = append(b, enShortMonths[day.Month()-1]...)
		b = append(b, ' ')
		b = appendYear4(b, day.Year())
	default:
		return day.Format(layout)
	}
	return string(b)
}

// DateText writes a day in the language of the app, and a day of the month in the style of the person. layout is
// one of the above, in English. A language without names of its own has the English ones.
func DateText(day time.Time, layout string) string {
	if style := Dates(); style != settings.DateLong {
		switch layout {
		case DayShort, DayFull, DayLong:
			return style.Write(day)
		case DayWeekday:
			return DateWords(day, dayInWeekShort) + ", " + style.Write(day)
		case DayAndWeek:
			return DateWords(day, DayInWeek) + ", " + style.Write(day)
		}
	}
	return DateWords(day, layout)
}

// DateWords writes a day with the name of its month, whatever the style of the person. It is for the days along
// a chart, where a date in full has no room, and for the example of that style. Every other place has DateText.
func DateWords(day time.Time, layout string) string {
	now := tongues[Language()]
	if now == nil {
		return writeEnglish(day, layout)
	}
	return now.write(day, layout)
}

// DaySaid is DateText for a day in a sentence: "el 3 abr" in Spanish, "Apr 3" in English.
func DaySaid(day time.Time, layout string) string {
	if now := tongues[Language()]; now != nil {
		return now.article + DateText(day, layout)
	}
	return DateText(day, layout)
}

func (l *tongue) write(day time.Time, layout string) string {
	if _, ok := l.layouts[layout]; !ok {
		return day.Format(layout)
	}
	var buf [32]byte
	b := buf[:0]
	month, week := day.Month()-1, day.Weekday()
	switch layout {
	case DayShort:
		b = strconv.AppendInt(b, int64(day.Day()), 10)
		b = append(b, ' ')
		b = append(b, l.shortMonths[month]...)
	case DayFull:
		b = strconv.AppendInt(b, int64(day.Day()), 10)
		b = append(b, ' ')
		b = append(b, l.shortMonths[month]...)
		b = append(b, ' ')
		b = appendYear4(b, day.Year())
	case DayLong:
		b = strconv.AppendInt(b, int64(day.Day()), 10)
		b = append(b, " de "...)
		b = append(b, l.months[month]...)
		b = append(b, " de "...)
		b = appendYear4(b, day.Year())
	case DayWeekday:
		b = append(b, l.shortDays[week]...)
		b = append(b, ',', ' ')
		b = strconv.AppendInt(b, int64(day.Day()), 10)
		b = append(b, ' ')
		b = append(b, l.shortMonths[month]...)
	case DayInWeek:
		return l.days[week]
	case dayInWeekShort:
		return l.shortDays[week]
	case DayAndWeek:
		b = append(b, l.days[week]...)
		b = append(b, ',', ' ')
		b = strconv.AppendInt(b, int64(day.Day()), 10)
		b = append(b, " de "...)
		b = append(b, l.months[month]...)
	case MonthFull:
		b = append(b, l.months[month]...)
		b = append(b, " de "...)
		b = appendYear4(b, day.Year())
	case MonthName:
		return l.months[month]
	case MonthShort:
		return l.shortMonths[month]
	case MonthAndYear:
		b = append(b, l.shortMonths[month]...)
		b = append(b, ' ')
		b = appendYear4(b, day.Year())
	case TimeOfDay:
		b = strconv.AppendInt(b, int64(day.Hour()), 10)
		b = append(b, ':')
		b = appendTwoDigits(b, day.Minute())
	default:
		return day.Format(layout)
	}
	return string(b)
}
