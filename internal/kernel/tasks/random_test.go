// SPDX-License-Identifier: MIT

package tasks_test

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
)

// anyTasks makes up to thirty tasks with days around today, written at any hour, and some of them
// steps of an earlier one.
func anyTasks(random *rand.Rand) []domain.Task {
	var out []domain.Task
	for i := range 5 + random.IntN(25) {
		one := task(fmt.Sprintf("t%02d", i), placed(random.IntN(6)))
		one.Priority = []tasks.Priority{tasks.Low, tasks.Medium, tasks.High}[random.IntN(3)]
		if random.IntN(4) > 0 {
			one.Due = time.Date(2026, time.March, random.IntN(70)-10, random.IntN(24), random.IntN(60), 0, 0, time.UTC)
		}
		if random.IntN(4) == 0 {
			done(&one)
		}
		if i > 0 && random.IntN(3) == 0 {
			one.ParentID = out[random.IntN(i)].ID
		}
		out = append(out, one)
	}
	return out
}

// byHand lists the household's own order, each task followed by its steps.
func byHand(t *testing.T, api tasks.API) []tasks.Row {
	t.Helper()
	return show(t, api, tasks.View{Sort: tasks.ByHand}).Rows
}

// TestAnyMoveKeepsEveryTaskOnce moves tasks onto others at random. Every task is there exactly once
// after each move, the moved one stands where the other one was, and the rest keep their order.
func TestAnyMoveKeepsEveryTaskOnce(t *testing.T) {
	moved := 0
	for seed := range uint64(30) {
		random := dice(seed)
		f, api := household(t, anyTasks(random)...)
		all := ids(t, f)
		slices.Sort(all)
		for range 25 {
			before := byHand(t, api)
			from := before[random.IntN(len(before))]
			var level []string // the tasks beside it
			for _, row := range before {
				if parentOf(row) == parentOf(from) {
					level = append(level, row.ID)
				}
			}
			target := level[random.IntN(len(level))]
			if _, err := api.Move(t.Context(), from.ID, target); err != nil {
				t.Fatalf("seed %d: %s onto %s: %v", seed, from.ID, target, err)
			}
			place := slices.Index(level, target)
			want := slices.Insert(slices.DeleteFunc(slices.Clone(level), func(id string) bool { return id == from.ID }), place, from.ID)
			var listed, got []string
			for _, row := range byHand(t, api) {
				listed = append(listed, row.ID)
				if parentOf(row) == parentOf(from) {
					got = append(got, row.ID)
				}
			}
			slices.Sort(listed)
			if now := ids(t, f); len(now) != len(all) || !slices.Equal(listed, all) {
				t.Fatalf("seed %d: after %s onto %s the list has %v, want each of %v once", seed, from.ID, target, listed, all)
			}
			if !slices.Equal(got, want) {
				t.Fatalf("seed %d: %s onto %s gives %v, want %v", seed, from.ID, target, got, want)
			}
			if target != from.ID {
				moved++
			}
		}
	}
	if moved < 200 {
		t.Errorf("only %d tasks moved: this tests too little", moved)
	}
}

func parentOf(row tasks.Row) string {
	if row.Parent == nil {
		return ""
	}
	return row.Parent.ID
}

// TestAnyTasksShowTheSameDays compares the list with the board and with every month of the calendar.
// A task has one day and one standing, late or not, wherever it is shown.
func TestAnyTasksShowTheSameDays(t *testing.T) {
	for seed := range uint64(40) {
		_, api := household(t, anyTasks(dice(seed))...)
		list, dated := map[string]tasks.Row{}, 0
		for _, row := range show(t, api, tasks.View{}).Rows {
			row.Depth = 0
			list[row.ID] = row
			want := tasks.DueStatus(tasks.DueNever)
			switch {
			case row.Done, row.Due.IsZero():
			case row.Due.Before(today):
				want = tasks.DueLate
			case row.Due.Equal(today):
				want = tasks.DueNow
			default:
				want = tasks.DueLater
			}
			if row.DueStatus != want {
				t.Errorf("seed %d: %s, due %v and done %v, is %q, want %q", seed, row.ID, row.Due, row.Done, row.DueStatus, want)
			}
			if !row.Due.IsZero() {
				dated++
			}
		}
		same := func(where string, row tasks.Row) {
			if !reflect.DeepEqual(row, list[row.ID]) {
				t.Errorf("seed %d: %s says\n%+v and the list\n%+v", seed, where, row, list[row.ID])
			}
		}
		for _, group := range []tasks.Group{"", tasks.ByLevel} {
			seen := map[string]int{}
			for _, column := range show(t, api, tasks.View{Layout: tasks.Board, Group: group}).Columns {
				for _, row := range column.Rows {
					seen[row.ID]++
					same("the board", row)
				}
			}
			for id := range list {
				if seen[id] != 1 {
					t.Errorf("seed %d: the board shows %s %d times", seed, id, seen[id])
				}
			}
		}
		for month := time.February; month <= time.June; month++ {
			cal := show(t, api, tasks.View{Layout: tasks.Calendar, Month: day(month, 15)})
			gridStart := dateutil.WeekStart(cal.Month, cal.WeekStart)
			gridEnd := gridStart.AddDate(0, 0, 41)
			for _, d := range cal.Days {
				for _, row := range d.Rows {
					same("the calendar", row)
					if !row.Due.Equal(d.Date) || d.Date.Before(gridStart) || d.Date.After(gridEnd) {
						t.Errorf("seed %d: %s is due %v and stands on %v outside 6-week grid [%v, %v] for %v", seed, row.ID, row.Due, d.Date, gridStart, gridEnd, month)
					}
					if d.Date.Month() == month {
						dated--
					}
				}
			}
		}
		if dated != 0 {
			t.Errorf("seed %d: the calendar and the list differ by %d dated tasks", seed, dated)
		}
	}
}
