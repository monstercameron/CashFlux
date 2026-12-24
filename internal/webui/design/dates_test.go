// SPDX-License-Identifier: MIT

package design

import (
	"testing"
	"time"
)

// Every language has all names, and writes every layout without a word of English left in it.
func TestDaysInOtherLanguages(t *testing.T) {
	layouts := []string{DayShort, DayFull, DayLong, DayWeekday, DayInWeek, DayAndWeek, MonthFull, MonthName, MonthShort, MonthAndYear, TimeOfDay}
	for language, words := range tongues {
		if len(words.months) != 12 || len(words.shortMonths) != 12 || len(words.days) != 7 || len(words.shortDays) != 7 {
			t.Errorf("%s lacks a name", language)
		}
		for _, layout := range layouts {
			if words.layouts[layout] == "" {
				t.Errorf("%s does not say how to write %q", language, layout)
			}
		}
	}
	day := time.Date(2026, time.September, 3, 9, 5, 0, 0, time.UTC)
	for layout, want := range map[string]string{
		DayShort: "3 sept", DayFull: "3 sept 2026", DayLong: "3 de septiembre de 2026", DayWeekday: "jue, 3 sept", DayInWeek: "jueves",
		DayAndWeek: "jueves, 3 de septiembre", MonthFull: "septiembre de 2026", MonthName: "septiembre", MonthShort: "sept", MonthAndYear: "sept 2026", TimeOfDay: "9:05",
	} {
		if got := tongues["es"].write(day, layout); got != want {
			t.Errorf("%s: %q, want %q", layout, got, want)
		}
		if got := DateText(day, layout); got != day.Format(layout) {
			t.Errorf("English is as it was: %q", got)
		}
	}
}
