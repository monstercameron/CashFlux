// SPDX-License-Identifier: MIT

package duedate

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/leanvectors"
)

// The days come from the Lean model in formal/lean/CashFlux/TypedDays.lean: a day without its year or month is the
// next one of that name, for a payment the last one, "next friday" is in the week after this one, and 3/4 is read as the person writes days.
func TestTypedDaysMatchTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "typed-days.tsv")
	if len(lines) < 1000 {
		t.Fatalf("%d lines, want at least 1000", len(lines))
	}
	for i, line := range lines {
		f := strings.Split(line, "\t")
		now, err := time.Parse("2006-1-2", f[2])
		if err != nil {
			t.Fatal(err)
		}
		start, err := strconv.Atoi(f[5])
		if err != nil {
			t.Fatal(err)
		}
		how := How{Order: map[string]Order{"0": MonthFirst, "1": DayFirst, "2": EitherWay}[f[1]], WeekStart: time.Weekday(start)}
		draft := how.parse("Water "+f[3], now.Add(15*time.Hour), f[0] == "1")
		got := "-"
		if !draft.Due.IsZero() {
			got = draft.Due.Format("2006-1-2")
		}
		if got != f[4] {
			t.Errorf("line %d, %q on %s, past %s, order %s: got %s, the model has %s", i+1, f[3], f[2], f[0], f[1], got, f[4])
		}
		if found := draft.Title == "Water"; found != (f[4] != "-") {
			t.Errorf("line %d, %q: the title is %q", i+1, f[3], draft.Title)
		}
	}
}
