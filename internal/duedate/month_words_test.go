// SPDX-License-Identifier: MIT

package duedate

import (
	"testing"
	"time"
)

// "Taxes the 15th of april" was due on January 15, and "rent june 31st" on the next 31st of any month.
func TestADaySaidWithAMonthIsOneOfThatMonth(t *testing.T) {
	now := time.Date(2026, time.December, 28, 0, 0, 0, 0, time.UTC)
	for said, want := range map[string]struct{ title, next, last string }{
		"Taxes the 15th of april":       {"Taxes", "2027-04-15", "2026-04-15"},
		"Taxes on april the 15th, 2028": {"Taxes", "2028-04-15", "2028-04-15"},
		"Taxes 15th of april 2028":      {"Taxes", "2028-04-15", "2028-04-15"},
		"Rent june 31st":                {"Rent june 31st", "0001-01-01", "0001-01-01"},
		"Rent the 31st of june":         {"Rent the 31st of june", "0001-01-01", "0001-01-01"},
		"Read the 5th of the books":     {"Read the books", "2027-01-05", "2026-12-05"},
		"In march the 5 kids":           {"In march the 5 kids", "0001-01-01", "0001-01-01"},
	} {
		ahead, past := Parse(said, now), ParsePast(said, now)
		if got := ahead.Due.Format(time.DateOnly); got != want.next || ahead.Title != want.title {
			t.Errorf("%q: got %s and %q, want %s and %q", said, got, ahead.Title, want.next, want.title)
		}
		if got := past.Due.Format(time.DateOnly); got != want.last {
			t.Errorf("%q as a payment: got %s, want %s", said, got, want.last)
		}
	}
}
