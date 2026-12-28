// SPDX-License-Identifier: MIT

package domain

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestTwiceAMonthKeepsItsDays covers #923: pay on the 15th and the last day of the month, and a bill on
// the 10th and the 25th, used to jump to the 1st and the 15th after the first payment.
func TestTwiceAMonthKeepsItsDays(t *testing.T) {
	for _, c := range []struct {
		days MonthDays
		next time.Time
		want string
	}{
		{MonthDays{15, LastDayOfMonth}, utcDay(2026, 1, 15), "2026-01-15 2026-01-31 2026-02-15 2026-02-28 2026-03-15 2026-03-31 2026-04-15 2026-04-30"},
		{MonthDays{10, 25}, utcDay(2026, 2, 25), "2026-01-10 2026-01-25 2026-02-10 2026-02-25 2026-03-10 2026-03-25 2026-04-10 2026-04-25"},
		{MonthDays{14, 30}, utcDay(2026, 2, 28), "2026-01-14 2026-01-30 2026-02-14 2026-02-28 2026-03-14 2026-03-30 2026-04-14 2026-04-30"},
		{MonthDays{}, utcDay(2026, 2, 1), "2026-01-01 2026-01-15 2026-02-01 2026-02-15 2026-03-01 2026-03-15 2026-04-01 2026-04-15"},
		{MonthDays{40, -3}, utcDay(2026, 2, 1), "2026-01-01 2026-01-15 2026-02-01 2026-02-15 2026-03-01 2026-03-15 2026-04-01 2026-04-15"},
	} {
		item := Recurring{Cadence: CadenceSemimonthly, NextDue: c.next, MonthDays: c.days}
		if got := written(item.DueDates(utcDay(2026, 1, 1), utcDay(2026, 4, 30))); got != c.want {
			t.Errorf("%v from %s:\n got %s\nwant %s", c.days, c.next.Format(time.DateOnly), got, c.want)
		}
		for range 5 {
			if after := item.Advance(); !after.DueBefore(after.NextDue).Equal(item.NextDue) || after.MonthDays != c.days {
				t.Fatalf("%v: a step on and back from %v does not return there", c.days, item.NextDue)
			}
			item = item.Advance()
		}
	}
	// Any other rhythm ignores the two days.
	if got := (Recurring{Cadence: CadenceMonthly, NextDue: utcDay(2026, 1, 31), MonthDays: MonthDays{10, 25}}).Advance().NextDue; !got.Equal(utcDay(2026, 2, 28)) {
		t.Errorf("monthly went to %v", got)
	}
}

func written(days []time.Time) string {
	out := make([]string, len(days))
	for i, day := range days {
		out[i] = day.Format(time.DateOnly)
	}
	return strings.Join(out, " ")
}

func TestMonthDays(t *testing.T) {
	for _, c := range []struct {
		one, other int
		want       MonthDays
		ok         bool
	}{
		{15, 1, MonthDays{}, true}, {31, 15, MonthDays{15, 31}, true}, {27, 28, MonthDays{27, 28}, true},
		{28, 31, MonthDays{}, false}, {10, 10, MonthDays{}, false}, {0, 15, MonthDays{}, false}, {15, 32, MonthDays{}, false},
	} {
		if got, ok := MonthDaysOf(c.one, c.other); got != c.want || ok != c.ok {
			t.Errorf("MonthDaysOf(%d, %d) = %v, %v", c.one, c.other, got, ok)
		}
	}
	for day := 1; day <= LastDayOfMonth; day++ {
		days := MonthDaysAround(day)
		first, second := days.Days()
		if first != day && second != day || second-first < 14 || second-first > 16 {
			t.Errorf("around the %d: %d and %d", day, first, second)
		}
	}
	days := MonthDays{10, 25}
	for on, want := range map[time.Time]time.Time{
		utcDay(2026, 3, 9): utcDay(2026, 3, 10), utcDay(2026, 3, 25): utcDay(2026, 3, 25),
		utcDay(2026, 3, 4): utcDay(2026, 3, 10), utcDay(2026, 3, 2): utcDay(2026, 2, 25),
	} {
		if got := days.Nearest(on); !got.Equal(want) {
			t.Errorf("nearest to %v = %v", on, got)
		}
	}
	if days.OnOrAfter(utcDay(2026, 3, 25)) != utcDay(2026, 3, 25) || days.OnOrAfter(utcDay(2026, 3, 26)) != utcDay(2026, 4, 10) {
		t.Error("the next of the 10th and the 25th from March 25 on, and from March 26 on")
	}
	if !(MonthDays{15, LastDayOfMonth}).Have(utcDay(2026, 2, 28)) || days.Have(utcDay(2026, 2, 28)) {
		t.Error("the last day of February belongs to the 15th and the last day, and not to the 10th and the 25th")
	}
}

// TestOlderBooksNeedNoMonthDays keeps the field out of what is saved for the 1st and the 15th.
func TestOlderBooksNeedNoMonthDays(t *testing.T) {
	item := Recurring{ID: "pay", Cadence: CadenceSemimonthly, NextDue: utcDay(2026, 1, 15)}
	saved, err := json.Marshal(item)
	if err != nil || strings.Contains(string(saved), "monthDays") {
		t.Fatalf("%s, %v", saved, err)
	}
	item.MonthDays = MonthDays{15, LastDayOfMonth}
	if saved, err = json.Marshal(item); err != nil || !strings.Contains(string(saved), `"monthDays":[15,31]`) {
		t.Fatalf("%s, %v", saved, err)
	}
	var back Recurring
	if err := json.Unmarshal(saved, &back); err != nil || back.MonthDays != item.MonthDays {
		t.Fatalf("%v, %v", back.MonthDays, err)
	}
}
