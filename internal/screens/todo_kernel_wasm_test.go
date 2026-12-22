// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

func TestTodoCommandsReachTheKernel(t *testing.T) {
	app := primaryTodoNotificationsApp(t)
	due := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	if err := app.PutTask(domain.Task{ID: "rent", Title: "Rent", Status: domain.StatusOpen, Priority: domain.PriorityMedium,
		Due: due, Recurrence: domain.CadenceMonthly}); err != nil {
		t.Fatal(err)
	}
	for _, done := range []bool{true, false, true} {
		if problem := setTaskDone("rent", done); problem != "" {
			t.Fatal(problem)
		}
	}
	addTaskChecklist("todo.tmplMonthEnd")
	next, steps := 0, 0
	for _, task := range app.Tasks() {
		if task.ID != "rent" && task.Title == "Rent" {
			next++
		}
		if task.ParentID != "" {
			steps++
			if task.Title == "" || task.Title[:4] == "todo" {
				t.Errorf("a step has no wording: %q", task.Title)
			}
		}
	}
	if next != 1 || steps != 5 {
		t.Errorf("%d next tasks and %d steps, want 1 and 5", next, steps)
	}
	if got, want := setTaskDone("gone", true), uistate.T("kernel.notFound"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTodoFormTurnsTextIntoFields(t *testing.T) {
	form := taskFields{Title: "x", Due: " 2026-03-31 ", LinkKind: "none", LinkID: "left over", Repeat: "monthly", Remind: "3"}
	got, err := form.input()
	if err != nil || got.LinkID != "" || got.RemindDays != 3 || got.Repeat != tasks.Monthly || got.Due.Day() != 31 {
		t.Errorf("got %+v, %v", got, err)
	}
	form.Due = "soon"
	if _, err := form.input(); uistate.KernelProblem(err) != uistate.T("todo.invalidDue") {
		t.Errorf("an unreadable day: %v", err)
	}
}
