// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func TestTheCourseOfARow(t *testing.T) {
	days := func(amounts ...int64) []design.DayAmount {
		var out []design.DayAmount
		at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		for _, cents := range amounts {
			out = append(out, design.DayAmount{Day: at, Amount: money.New(cents, "USD")})
			at = at.AddDate(0, 0, 10)
		}
		return out
	}
	s, rows, _ := drawRows(t, "/t", design.Row{ID: "a", Title: "Checking"})
	for _, test := range []struct {
		name, path string
		row        design.Row
	}{
		{"up and down", "M0.0 22.0L50.0 2.0L100.0 12.0", design.Row{Course: days(10000, 30000, 20000)}},
		{"no change", "M0.0 12.0L100.0 12.0", design.Row{Course: days(500, 500)}},
		{"a single day", "", design.Row{Course: days(500)}},
		{"a meter has the place", "", design.Row{Course: days(500, 600), Meter: &design.Meter{Percent: 5}}},
	} {
		test.row.ID, test.row.Title = "a", "Checking"
		rows.Set([]design.Row{test.row})
		s.Flush()
		got := ""
		for _, line := range s.QueryAll("svg[data-course] path") {
			got, _ = line.Attr("d")
		}
		if got != test.path {
			t.Errorf("%s: the line is %q, want %q", test.name, got, test.path)
		}
	}
}
