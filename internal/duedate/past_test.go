// SPDX-License-Identifier: MIT

package duedate

import (
	"testing"
	"time"
)

func TestParsePast(t *testing.T) {
	now := time.Date(2026, time.December, 22, 23, 0, 0, 0, time.FixedZone("UTC-5", -5*60*60)) // a Tuesday
	for text, want := range map[string]string{
		"lunch friday":               "2026-12-18",
		"lunch tuesday":              "2026-12-22",
		"lunch on wednesday":         "2026-12-16",
		"lunch next friday":          "2027-01-01",
		"lunch dec 5":                "2026-12-05",
		"lunch dec 24":               "2025-12-24",
		"lunch 12/24":                "2025-12-24",
		"lunch 12/24/2026":           "2026-12-24",
		"lunch dec 5 2025":           "2025-12-05",
		"lunch 5 dec, 2025":          "2025-12-05",
		"lunch dec 5 1":              "2026-12-05",
		"lunch feb 30 2025":          "",
		"lunch feb 29":               "2024-02-29",
		"lunch the 3rd":              "2026-12-03",
		"lunch the 31st":             "2026-10-31",
		"lunch yesterday":            "2026-12-21",
		"lunch tomorrow":             "2026-12-23",
		"gym monthly":                "",
		"a lunch with nothing in it": "",
	} {
		got := ""
		if d := ParsePast(text, now); !d.Due.IsZero() {
			got = d.Due.Format("2006-01-02")
		}
		if got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

// The app writes April 3 as 03/04/2026 for whoever has chosen that style, so 3/4 is that day and not March 4.
// Where nobody can say which number is the month, the words stay where they are.
func TestTheOrderOfANumericDay(t *testing.T) {
	now := time.Date(2026, time.December, 22, 9, 0, 0, 0, time.UTC)
	for text, want := range map[string][3]string{ // month first, day first, either way
		"rent 3/4":        {"2026-03-04", "2026-04-03", ""},
		"rent 3/4/2027":   {"2027-03-04", "2027-04-03", ""},
		"rent 15/3":       {"", "2026-03-15", "2026-03-15"},
		"rent 3/15":       {"2026-03-15", "", "2026-03-15"},
		"rent 5/5":        {"2026-05-05", "2026-05-05", "2026-05-05"},
		"rent 31/2":       {"", "", ""},
		"rent 13/13":      {"", "", ""},
		"rent 0/4":        {"", "", ""},
		"rent 2026-03-04": {"2026-03-04", "2026-03-04", "2026-03-04"},
	} {
		for i, order := range []Order{MonthFirst, DayFirst, EitherWay} {
			got, read := "", How{Order: order}.ParsePast(text, now)
			if !read.Due.IsZero() {
				got = read.Due.Format(time.DateOnly)
			}
			if got != want[i] || got == "" && read.Title != text {
				t.Errorf("%q, order %d: %q with the title %q, want %q", text, order, got, read.Title, want[i])
			}
		}
	}
}
