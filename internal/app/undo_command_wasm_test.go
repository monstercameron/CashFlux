// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/auditview"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// commandUndoFixture is the app with the kernel on it and a disk that saves at once.
func commandUndoFixture(t *testing.T) (*appstate.App, *apphost.Host) {
	t.Helper()
	a := assistantUndoFixture(t)
	a.SetDurableWriter(func(revision uint64, done func(appstate.DurableResult)) {
		cursor, _ := a.Store().ChangeCursor()
		publishDurableUndo(cursor)
		done(appstate.DurableResult{Revision: revision})
	})
	host, err := uistate.Kernel()
	if err != nil {
		t.Fatal(err)
	}
	return a, host
}

func addTask(t *testing.T, host *apphost.Host, id string) string {
	t.Helper()
	receipt, err := host.Tasks.Add(context.Background(), tasks.Draft{ID: id, Fields: tasks.Fields{Title: id}})
	if err != nil {
		t.Fatal(err)
	}
	if receipt.EntryID == "" {
		t.Fatal("the command wrote no entry")
	}
	return receipt.EntryID
}

func hasTask(t *testing.T, a *appstate.App, id string) bool {
	t.Helper()
	_, ok, err := a.Store().GetTask(id)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

// undoKey presses undo, or redo, and waits for the answer.
func undoKey(t *testing.T, redo bool) error {
	t.Helper()
	answer := make(chan error, 1)
	undoLastChangeThen(redo, func(err error) { answer <- err })
	return <-answer
}

// Each command of the kernel is one step, also when several came before the app looked, and the
// history has it once (#594, #597).
func TestEachCommandIsOneUndoStep(t *testing.T) {
	a, host := commandUndoFixture(t)
	before, err := a.AuditTrail()
	if err != nil {
		t.Fatal(err)
	}
	first, second := addTask(t, host, "first"), addTask(t, host, "second")
	if err := a.PutTask(domain.Task{ID: "old", Title: "old", Status: domain.StatusOpen, Priority: domain.PriorityMedium}); err != nil {
		t.Fatal(err)
	}
	captureUndoPoint()
	if len(undoPending) != 3 || pendingID(0) != first || pendingID(1) != second {
		t.Fatalf("%d steps, %q and %q first; want the two commands and what the old screen wrote", len(undoPending), pendingID(0), pendingID(1))
	}
	trail, err := a.AuditTrail()
	if err != nil {
		t.Fatal(err)
	}
	if got := len(trail) - len(before); got != 3 {
		t.Fatalf("three changes made %d entries", got)
	}

	for _, want := range [][3]bool{{true, true, false}, {true, false, false}, {false, false, false}} {
		if err := undoKey(t, false); err != nil {
			t.Fatal(err)
		}
		if got := [3]bool{hasTask(t, a, "first"), hasTask(t, a, "second"), hasTask(t, a, "old")}; got != want {
			t.Fatalf("after undo first, second, old are there: %v, want %v", got, want)
		}
	}
	for _, want := range [][3]bool{{true, false, false}, {true, true, false}, {true, true, true}} {
		if err := undoKey(t, true); err != nil {
			t.Fatal(err)
		}
		if got := [3]bool{hasTask(t, a, "first"), hasTask(t, a, "second"), hasTask(t, a, "old")}; got != want {
			t.Fatalf("after redo first, second, old are there: %v, want %v", got, want)
		}
	}
	if trail, err = a.AuditTrail(); err != nil || len(auditlog.Undone(trail)) != 0 {
		t.Fatalf("everything is back, and %d changes are undone: %v", len(auditlog.Undone(trail)), err)
	}
}

// A command that was taken back from its message is not the next step any more: the undo key takes
// the one before it.
func TestUndoKeyLeavesOutWhatWasUndoneElsewhere(t *testing.T) {
	a, host := commandUndoFixture(t)
	addTask(t, host, "first")
	receipt, err := host.Tasks.Add(context.Background(), tasks.Draft{ID: "second", Fields: tasks.Fields{Title: "second"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.Kernel.Undo(context.Background(), receipt); err != nil {
		t.Fatal(err)
	}
	captureUndoPoint()
	cursor, err := a.Store().ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	publishDurableUndo(cursor)
	if err := undoKey(t, false); err != nil {
		t.Fatal(err)
	}
	if hasTask(t, a, "first") || hasTask(t, a, "second") {
		t.Fatal("undo did not take back the command before the one that was undone already")
	}
}

// When a later change stands on the command, undo is refused, nothing changes and the step stays.
func TestUndoOfACommandIsRefusedWhenItsRecordChanged(t *testing.T) {
	a, host := commandUndoFixture(t)
	entry := addTask(t, host, "first")
	captureUndoPoint()
	task, _, err := a.Store().GetTask("first")
	if err != nil {
		t.Fatal(err)
	}
	task.Title = "changed on another device"
	if err := applyOthersChanges(a, func() error { return a.Store().PutTask(task) }); err != nil {
		t.Fatal(err)
	}
	if err := undoKey(t, false); err == nil {
		t.Fatal("undo removed a task that somebody else had changed")
	}
	if !hasTask(t, a, "first") || newestUndoID() != entry {
		t.Fatalf("there: %v, next step %q, want %q", hasTask(t, a, "first"), newestUndoID(), entry)
	}
}

// One run of the assistant that used several commands has one receipt, and undoing it takes all of
// them back and nothing before them.
func TestAssistantReceiptTakesBackAllItsCommands(t *testing.T) {
	a, host := commandUndoFixture(t)
	addTask(t, host, "mine")
	captureAssistantBaseline()
	auditview.SetSessionActor(auditview.ActorAssistant)
	addTask(t, host, "one")
	last := addTask(t, host, "two")
	id, changed := captureAssistantReceipt()
	auditview.SetSessionActor("")
	if !changed || id != last {
		t.Fatalf("receipt %q (%v), want the last command %q", id, changed, last)
	}
	answer := make(chan error, 1)
	if !undoExpected(id, func(err error) { answer <- err }) {
		t.Fatal("the undo was not accepted")
	}
	if err := <-answer; err != nil {
		t.Fatal(err)
	}
	if hasTask(t, a, "one") || hasTask(t, a, "two") || !hasTask(t, a, "mine") {
		t.Fatal("the undo did not take back exactly what the assistant did")
	}
}

// What follows from an undo is no step, also when the app looks between the two: it has nothing to do
// with the steps before the undo.
func TestFollowUpOfAnUndoIsNoStep(t *testing.T) {
	a, host := commandUndoFixture(t)
	first := addTask(t, host, "first")
	receipt, err := host.Tasks.Add(context.Background(), tasks.Draft{ID: "second", Fields: tasks.Fields{Title: "second"}})
	if err != nil {
		t.Fatal(err)
	}
	captureUndoPoint()
	if _, err := host.Kernel.Undo(context.Background(), receipt); err != nil {
		t.Fatal(err)
	}
	captureUndoPoint()
	undone, err := a.Store().ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Store().PutTask(domain.Task{ID: "follows", Title: "follows", Status: domain.StatusOpen, Priority: domain.PriorityMedium}); err != nil {
		t.Fatal(err)
	}
	if err := a.Store().MarkFollowUps(undone); err != nil {
		t.Fatal(err)
	}
	captureUndoPoint()
	if len(undoPending) != 2 || pendingID(0) != first || pendingID(1) != receipt.EntryID {
		t.Fatalf("%d steps, want only the two commands", len(undoPending))
	}
	addTask(t, host, "third")
	if err := undoKey(t, false); err != nil {
		t.Fatal(err)
	}
	if hasTask(t, a, "third") || !hasTask(t, a, "first") || !hasTask(t, a, "follows") {
		t.Fatal("undo did not take back exactly the newest command")
	}
}
