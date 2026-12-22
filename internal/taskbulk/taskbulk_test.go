// SPDX-License-Identifier: MIT

package taskbulk

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

var now = time.Date(2026, time.August, 16, 15, 30, 0, 0, time.UTC)

func d(y int, m time.Month, day int) time.Time {
	return time.Date(y, m, day, 0, 0, 0, 0, time.UTC)
}

func TestDueShifts(t *testing.T) {
	task := domain.Task{ID: "a", Due: d(2026, time.August, 10)}
	noDue := domain.Task{ID: "e"}

	cases := []struct {
		shift DueShift
		task  domain.Task
		want  time.Time
		has   bool
	}{
		{ShiftToday, task, d(2026, time.August, 16), true},
		{ShiftTomorrow, task, d(2026, time.August, 17), true},
		{ShiftNextWeek, task, d(2026, time.August, 23), true},
		{ShiftNextMonth, task, d(2026, time.September, 16), true},
		// Relative: from the task's OWN date, so a set that slipped together keeps
		// its internal order.
		{ShiftPushWeek, task, d(2026, time.August, 17), true},
		// …but a task with no date has nothing to push, so it lands a week out.
		{ShiftPushWeek, noDue, d(2026, time.August, 23), true},
		{ShiftClear, task, time.Time{}, false},
		{ShiftNone, task, d(2026, time.August, 10), true},
	}
	for _, c := range cases {
		got, has := DueAfter(c.task, c.shift, now)
		if has != c.has || !got.Equal(c.want) {
			t.Errorf("DueAfter(%s) = %v,%v want %v,%v", c.shift, got.Format("2006-01-02"), has,
				c.want.Format("2006-01-02"), c.has)
		}
	}
}

// A reschedule must land on midnight — a due time inherited from whenever the
// task was created makes same-day tasks sort in an order nobody chose.
func TestDueShiftLandsOnMidnight(t *testing.T) {
	got, _ := DueAfter(domain.Task{Due: time.Date(2026, time.August, 10, 13, 45, 0, 0, time.UTC)}, ShiftPushWeek, now)
	if h, m, s := got.Clock(); h != 0 || m != 0 || s != 0 {
		t.Errorf("shifted due = %v, want midnight", got)
	}
}

// Days are the household's: at 20:00 on the 16th in a zone west of UTC it is still the 16th.
func TestDueShiftUsesTheHouseholdsDay(t *testing.T) {
	evening := time.Date(2026, time.January, 31, 20, 0, 0, 0, time.FixedZone("west", -8*60*60))
	for shift, want := range map[DueShift]time.Time{
		ShiftToday:     d(2026, time.January, 31),
		ShiftTomorrow:  d(2026, time.February, 1),
		ShiftNextMonth: d(2026, time.February, 28),
	} {
		if got, _ := DueAfter(domain.Task{}, shift, evening); got != want {
			t.Errorf("%s = %v, want %v", shift, got, want)
		}
	}
}

func TestDueShiftValid(t *testing.T) {
	for _, shift := range []DueShift{ShiftToday, ShiftTomorrow, ShiftNextWeek, ShiftNextMonth, ShiftPushWeek, ShiftClear} {
		if !shift.Valid() {
			t.Errorf("%s is refused", shift)
		}
	}
	for _, shift := range []DueShift{ShiftNone, "someday"} {
		if shift.Valid() {
			t.Errorf("%q moves nothing but is accepted", shift)
		}
	}
}

func TestRange(t *testing.T) {
	order := []string{"a", "b", "c", "e"}
	if got := Range(order, "b", "e"); len(got) != 3 || got[0] != "b" || got[2] != "e" {
		t.Errorf("Range(b,e) = %v", got)
	}
	// Backwards is the same range — you can drag a selection either way.
	if got := Range(order, "e", "b"); len(got) != 3 || got[0] != "b" {
		t.Errorf("Range(e,b) = %v", got)
	}
	if got := Range(order, "a", "ghost"); got != nil {
		t.Errorf("Range with a missing anchor = %v, want nil", got)
	}
}
