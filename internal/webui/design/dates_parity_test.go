// SPDX-License-Identifier: MIT

package design_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func TestDateTextMatchesTimeFormatInEnglish(t *testing.T) {
	prev := design.Language()
	t.Cleanup(func() { design.SetLanguage(prev) })
	design.SetLanguage("en")

	layouts := []string{
		design.DayShort,
		design.DayFull,
		design.DayLong,
		design.DayWeekday,
		design.DayInWeek,
		design.DayAndWeek,
		design.MonthFull,
		design.MonthName,
		design.MonthShort,
		design.MonthAndYear,
		design.TimeOfDay,
	}
	days := []time.Time{
		time.Date(2026, time.January, 1, 0, 5, 0, 0, time.UTC),
		time.Date(2026, time.December, 31, 23, 59, 0, 0, time.UTC),
		time.Date(2024, time.February, 29, 12, 30, 0, 0, time.UTC),
		time.Date(5, time.July, 4, 9, 0, 0, 0, time.UTC),
	}
	for _, day := range days {
		for _, layout := range layouts {
			want := day.Format(layout)
			if got := design.DateText(day, layout); got != want {
				t.Errorf("DateText(%v, %q) = %q, want %q", day, layout, got, want)
			}
			if got := design.DaySaid(day, layout); got != want {
				t.Errorf("DaySaid(%v, %q) = %q, want %q", day, layout, got, want)
			}
		}
	}
}

// A day of the month is written in the style of the person, in every language. What has no day of the month stays
// in words, and so do the days along a chart.
func TestDateTextFollowsTheStyle(t *testing.T) {
	spoken := design.Language()
	t.Cleanup(func() { design.SetLanguage(spoken); design.SetDates(prefs.DateLong) })
	day := time.Date(2026, time.March, 14, 15, 9, 0, 0, time.UTC) // a Saturday
	full := map[prefs.DateStyle]string{prefs.DateISO: "2026-03-14", prefs.DateUS: "03/14/2026", prefs.DateEU: "14/03/2026"}
	for tongue, words := range map[string]struct {
		short, long, article string
		stay                 map[string]string
	}{
		"en": {short: "Sat", long: "Saturday", stay: map[string]string{
			design.DayInWeek: "Saturday", design.MonthFull: "March 2026", design.MonthName: "March", design.MonthShort: "Mar", design.MonthAndYear: "Mar 2026", design.TimeOfDay: "3:09 PM"}},
		"es": {short: "sáb", long: "sábado", article: "el ", stay: map[string]string{
			design.DayInWeek: "sábado", design.MonthFull: "marzo de 2026", design.MonthName: "marzo", design.MonthShort: "mar", design.MonthAndYear: "mar 2026", design.TimeOfDay: "15:09"}},
	} {
		design.SetLanguage(tongue)
		for style, date := range full {
			design.SetDates(style)
			want := map[string]string{design.DayShort: date, design.DayFull: date, design.DayLong: date, design.DayWeekday: words.short + ", " + date, design.DayAndWeek: words.long + ", " + date}
			for layout, text := range words.stay {
				want[layout] = text
			}
			for layout, text := range want {
				if got := design.DateText(day, layout); got != text {
					t.Errorf("%s, %s: DateText(%q) = %q, want %q", tongue, style, layout, got, text)
				}
				if got := design.DaySaid(day, layout); got != words.article+text {
					t.Errorf("%s, %s: DaySaid(%q) = %q, want %q", tongue, style, layout, got, words.article+text)
				}
			}
			if got, want := design.DateWords(day, design.DayShort), map[string]string{"en": "Mar 14", "es": "14 mar"}[tongue]; got != want {
				t.Errorf("%s, %s: along a chart %q, want %q", tongue, style, got, want)
			}
		}
	}
}
