// SPDX-License-Identifier: MIT

package design_test

import (
	"testing"
	"time"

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
