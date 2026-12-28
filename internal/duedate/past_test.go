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
