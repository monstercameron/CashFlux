// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// whole keeps a date on one line: a browser may break it at a space, and after the dash of 2026-04-03.
var whole = strings.NewReplacer(" ", "\u00a0", "-", "-\u2060")

func wholeDate(s string) string { return whole.Replace(s) }

// Day writes a day the way a person would say it: "today", "Friday" within a week of today,
// "Apr 3" this year, "Apr 3, 2027" otherwise. Both days come from the kernel. It is for a day in a sentence,
// where some languages put an article before it: "vence el 3 abr". DayAlone is for one that stands by itself.
func Day(ctx context.Context, day, today time.Time) string { return dayAs(ctx, day, today, DaySaid) }

// OnDay writes a day after a verb: "on Friday", "on Dec 5", but "today".
func OnDay(ctx context.Context, day, today time.Time) string {
	text := Day(ctx, day, today)
	if nearDay(day, today) {
		return text
	}
	return i18n.T(ctx, "web.day.on", i18n.Str("day", text))
}

// nearDay reports whether a day has a name of its own: yesterday, today or tomorrow.
func nearDay(day, today time.Time) bool {
	days := int(day.Sub(today) / (24 * time.Hour))
	return days >= -1 && days <= 1
}

// DayAlone is Day for a place that has only the day, such as a column or a fact, and for two days with a word
// between them: "3 abr a 9 abr".
func DayAlone(ctx context.Context, day, today time.Time) string {
	return dayAs(ctx, day, today, DateText)
}

// DayStarts is DayAlone where a line begins with it: "Yesterday", "Apr 3".
func DayStarts(ctx context.Context, day, today time.Time) string {
	text := DayAlone(ctx, day, today)
	first, size := utf8.DecodeRuneInString(text)
	return string(unicode.ToUpper(first)) + text[size:]
}

func dayAs(ctx context.Context, day, today time.Time, write func(day time.Time, layout string) string) string {
	switch days := int(day.Sub(today) / (24 * time.Hour)); {
	case nearDay(day, today):
		return i18n.T(ctx, [...]string{"web.day.yesterday", "web.day.today", "web.day.tomorrow"}[days+1])
	case days > 1 && days < 7:
		return wholeDate(write(day, DayInWeek))
	case day.Year() == today.Year():
		return wholeDate(write(day, DayShort))
	}
	return wholeDate(write(day, DayFull))
}

// DayStored writes a day for a text that is kept, such as the note of a payment or the title of a to-do: "Apr 3,
// 2026", whatever day it is. Words like "Monday" mean another day a week later.
func DayStored(day time.Time) string { return DaySaid(day, DayFull) }

// ByDay draws a part anew when a new day begins, for one that is told the day only once, such as the calendar
// of Widgets. today is followed; what draw keeps between two days has to be made outside of it.
func ByDay(today rx.Getter[time.Time], draw func(ctx context.Context, today time.Time) h.Node) h.Node {
	return h.Key(func(t *rx.Track) string { return today(t).Format(time.DateOnly) }, func(ctx context.Context, day string) h.Node {
		at, _ := time.Parse(time.DateOnly, day) // it was written a line above
		return draw(ctx, at)
	})
}

// Month writes a month: "March 2026".
func Month(day time.Time) string { return DateText(day, MonthFull) }
