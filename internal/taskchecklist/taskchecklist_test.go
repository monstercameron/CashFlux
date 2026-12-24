// SPDX-License-Identifier: MIT

package taskchecklist

import (
	"testing"
	"time"
)

func day(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }

func TestMonthEndCloseIsDueOnTheLastDay(t *testing.T) {
	close := Templates(day(time.February, 10))[0]
	if close.Key != "todo.tmplMonthEnd" || !close.Due.Equal(day(time.February, 28)) {
		t.Fatalf("got %+v", close)
	}
	for i, want := range []time.Time{day(time.February, 26), day(time.February, 26), day(time.February, 27), day(time.February, 27), day(time.February, 28)} {
		if got := close.Steps[i].Due; !got.Equal(want) {
			t.Errorf("step %d is due %v, want %v", i, got, want)
		}
	}
}

// On any day of the year no step starts out overdue, none is due after its checklist, and the
// steps are in the order they are done.
func TestStepsAreDueInOrderAndNeverBeforeToday(t *testing.T) {
	for today := day(time.January, 1); today.Year() == 2026; today = today.AddDate(0, 0, 1) {
		for _, list := range Templates(today) {
			previous := today
			for _, step := range list.Steps {
				if step.Due.Before(previous) || step.Due.After(list.Due) {
					t.Fatalf("%s on %v: %s is due %v, list %v", list.Key, today, step.Key, step.Due, list.Due)
				}
				previous = step.Due
			}
			if len(list.Steps) < 4 || !previous.Equal(list.Due) {
				t.Fatalf("%s on %v ends on %v with %d steps", list.Key, today, previous, len(list.Steps))
			}
		}
	}
}
