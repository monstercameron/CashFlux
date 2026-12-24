// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/history"
	kernelgoals "github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/workflow"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
)

// contributionUndoHistory exercises the production capture and Undo/Redo paths.
// SQL commits are acknowledged synchronously here; browser durability has its
// separate persistence tests and must never rerun the contribution on retry.
func contributionUndoHistory(t *testing.T, a *appstate.App) {
	t.Helper()
	oldStack, oldSnap := undoStack, lastUndoSnap
	oldCapture, oldPending := undoCaptureCursor, undoPending
	oldApplying, oldPersistence, oldDurable := applyingUndo, undoPersistencePending, undoDurableCursor
	oldApp, oldRev := lastUndoCaptureApp, lastUndoCaptureRev
	t.Cleanup(func() {
		undoStack, lastUndoSnap = oldStack, oldSnap
		undoCaptureCursor, undoPending = oldCapture, oldPending
		applyingUndo, undoPersistencePending, undoDurableCursor = oldApplying, oldPersistence, oldDurable
		lastUndoCaptureApp, lastUndoCaptureRev = oldApp, oldRev
	})
	undoStack = history.NewStack(4 * 1024 * 1024)
	applyingUndo, undoPersistencePending = false, false
	initUndo()
	a.SetDurableWriter(func(revision uint64, done func(appstate.DurableResult)) {
		cursor, err := a.Store().ChangeCursor()
		if err == nil {
			publishDurableUndo(cursor)
		}
		done(appstate.DurableResult{Revision: revision, Err: err})
	})
}

func contributionUndoRequest(t *testing.T, redo bool) error {
	t.Helper()
	called := false
	var result error
	undoLastChangeThen(redo, func(err error) { called, result = true, err })
	if !called {
		t.Fatal("synchronous test durability did not complete Undo/Redo")
	}
	return result
}

// contributionAccounts adds two cash accounts and returns the one the goal is linked to.
func contributionAccounts(t *testing.T, a *appstate.App) domain.Account {
	t.Helper()
	bank := domain.Account{ID: "bank", Name: "Bank", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	wallet := bank
	wallet.ID, wallet.Name, wallet.OpeningBalance = "wallet", "Wallet", money.New(5000, "USD")
	for _, account := range []domain.Account{bank, wallet} {
		if err := a.PutAccount(account); err != nil {
			t.Fatal(err)
		}
	}
	return bank
}

func contributionMove(t *testing.T, cents int64) {
	t.Helper()
	host, err := uistate.Kernel()
	if err != nil {
		t.Fatal(err)
	}
	amount := money.New(cents, "USD")
	if _, err := host.OldGoals.Save(t.Context(), kernelgoals.SetAside{ID: "move", GoalID: "contribution", FromID: "wallet", AccountID: "bank", Amount: &amount}); err != nil {
		t.Fatal(err)
	}
}

func TestGoalContributionGlobalUndoRedoIncludesLedgerAndWorkflowEffects(t *testing.T) {
	goal := contributionHostGoal(100)
	a, _, _ := contributionHostApp(t, goal)
	contributionAccounts(t, a)
	if err := a.Store().PutWorkflow(workflow.Workflow{ID: "celebrate", Name: "Celebrate", Enabled: true,
		Trigger: workflow.Trigger{Kind: workflow.TriggerGoalReached},
		Actions: []workflow.Action{{Kind: workflow.ActionCreateTask, Title: "Plan the trip"}}}); err != nil {
		t.Fatal(err)
	}
	contributionUndoHistory(t, a)
	contributionMove(t, 900)
	if len(a.Transactions()) != 2 || len(a.Tasks()) != 1 || len(a.WorkflowRuns()) != 1 {
		t.Fatalf("contribution did not create complete operation: %+v", a.Transactions())
	}
	afterGoal := a.Goals()[0]
	afterTxn, afterTasks, afterRuns := a.Transactions(), a.Tasks(), a.WorkflowRuns()
	if err := contributionUndoRequest(t, false); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a.Goals()[0], goal) || len(a.Transactions()) != 0 || len(a.Tasks()) != 0 || len(a.WorkflowRuns()) != 0 {
		t.Fatal("global Undo left part of the contribution or its workflow effects")
	}
	if err := contributionUndoRequest(t, true); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a.Goals()[0], afterGoal) || !reflect.DeepEqual(a.Transactions(), afterTxn) || !reflect.DeepEqual(a.Tasks(), afterTasks) || !reflect.DeepEqual(a.WorkflowRuns(), afterRuns) {
		t.Fatal("global Redo lost records or reran contribution workflows")
	}
}

func TestGoalContributionGlobalUndoConflictKeepsWholeOperation(t *testing.T) {
	goal := contributionHostGoal(100)
	a, _, _ := contributionHostApp(t, goal)
	contributionAccounts(t, a)
	contributionUndoHistory(t, a)
	contributionMove(t, 200)
	// Capture the contribution first, then model an intervening edit that was
	// observed by another capture consumer. The checked replay must protect it.
	captureUndoPoint()
	cursor, err := a.Store().ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	publishDurableUndo(cursor)
	changed := a.Goals()[0]
	changed.Notes = "Keep the intervening edit"
	if err := a.Store().PutGoal(changed); err != nil {
		t.Fatal(err)
	}
	lastUndoCaptureRev = a.Rev()
	if err := contributionUndoRequest(t, false); err == nil {
		t.Fatal("global Undo overwrote intervening goal metadata")
	}
	if !reflect.DeepEqual(a.Goals()[0], changed) || len(a.Transactions()) != 2 || len(changed.Contributions) != 1 || !undoStack.CanUndo() {
		t.Fatal("conflicting Undo partially reversed the contribution or lost its retry position")
	}
}

func TestGoalContributionHostLedgerFailureRetainsFormAndRetriesOnce(t *testing.T) {
	goal := contributionHostGoal(100)
	goal.TargetAmount = money.New(2000, "USD") // keep this retry below celebration thresholds
	a, edit, notice := contributionHostApp(t, goal)
	account := contributionAccounts(t, a)
	f := render.New(t, render.WithQueuedScheduler())
	defer f.Cleanup()
	renderContributionHost(f, goal.ID)
	contributionHostInput(t, f, goal.ID, "2.00", true)
	// An account changes after typing, so no two are left to move dollars between. Nothing may be
	// set aside then.
	account.Currency = "EUR"
	if err := a.PutAccount(account); err != nil {
		t.Fatal(err)
	}
	rev := a.Rev()
	contributionHostForm(t, f).Submit()
	f.Stabilize()
	if !reflect.DeepEqual(a.Goals()[0], goal) || len(a.Transactions()) != 0 || a.Rev() != rev || notice.Get().Seq != 0 || edit.Get().ID != goal.ID || f.ByRole("alert", "") == nil {
		t.Fatalf("failed ledger posting mutated progress or closed its form: %s", f.Text())
	}
	account.Currency = "USD"
	if err := a.PutAccount(account); err != nil {
		t.Fatal(err)
	}
	contributionHostForm(t, f).Submit()
	f.Stabilize()
	stored := a.Goals()[0]
	if stored.CurrentAmount.Amount != 100 || len(stored.Allocations) != 1 || stored.Allocations[0].Amount != money.New(200, "USD") || len(stored.Contributions) != 1 || len(a.Transactions()) != 2 || edit.Get().ID != "" || !notice.Get().Undoable {
		t.Fatalf("corrected retry contributed more than once or failed to close: %s", f.Text())
	}
	if notice.Get().Text == uistate.T("goals.completionPrompt") {
		t.Fatal("partial contribution announced goal completion")
	}
}
