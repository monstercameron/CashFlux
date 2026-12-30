// SPDX-License-Identifier: MIT

package apphost

import (
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// TestCourierDoesNotRunErrandsOnUndoRedoOrWhole verifies that workflow errands never execute during
// Setup.StartOwn (Whole), Undo, or Redo.
func TestCourierDoesNotRunErrandsOnUndoRedoOrWhole(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, time.April, 15, 18, 0, 0, 0, time.FixedZone("EDT", -4*3600))
	today := time.Date(2026, time.April, 15, 0, 0, 0, 0, time.UTC)

	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	app.SetClock(func() time.Time { return now })
	dev := new(household.Memory)
	host, err := New(app, Options{Device: dev, Settings: device.New(app, device.Options{})})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.Household.AddPerson(ctx, household.PersonDraft{ID: "m1", Name: "Alice", Role: domain.RoleOwner}); err != nil {
		t.Fatal(err)
	}
	_ = dev.Choose("m1")
	if _, err := host.Categories.Add(ctx, categories.Draft{ID: "c-bills", Name: "Bills", Kind: categories.Spending}); err != nil {
		t.Fatal(err)
	}
	if _, err := host.Accounts.Add(ctx, accounts.Draft{
		ID:      "a-chk",
		Details: accountedit.Details{Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID},
		Start:   &accounts.Start{Amount: money.New(1000_00, "USD")},
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutRecurring(domain.Recurring{
		ID: "r-due", Label: "Internet", Amount: money.New(-60_00, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: today, AccountID: "a-chk", CategoryID: "c-bills", Autopost: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Store().PutWorkflow(workflow.Workflow{
		ID: "wf-post", Name: "Post due", Enabled: true,
		Trigger: workflow.Trigger{Kind: workflow.TriggerManual},
		Actions: []workflow.Action{{Kind: workflow.ActionPostRecurring}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Store().PutWorkflowRun(workflow.Run{
		ID: "run-1", WorkflowID: "wf-post", At: now.Format(time.RFC3339), Matched: true,
		Effects: []workflow.Effect{{Kind: workflow.ActionPostRecurring, State: workflow.EffectWaiting}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.SetKV("cashflux:sampleActive", "1"); err != nil {
		t.Fatal(err)
	}

	txnsBefore := len(app.Transactions())
	sp, err := host.Setup.Page(ctx, setup.View{})
	if err != nil {
		t.Fatal(err)
	}
	startRec, err := host.Setup.StartOwn(ctx, sp.Own.Mark)
	if err != nil {
		t.Fatalf("Setup.StartOwn: %v", err)
	}
	undoRec, err := host.Kernel.Undo(ctx, startRec)
	if err != nil {
		t.Fatalf("Kernel.Undo(StartOwn): %v", err)
	}
	if got := len(app.Transactions()); got != txnsBefore {
		t.Fatalf("Undo(StartOwn) created %d new transaction(s); got %d, want %d", got-txnsBefore, got, txnsBefore)
	}
	if _, err := host.Kernel.Undo(ctx, undoRec); err != nil {
		t.Fatalf("Kernel.Redo(StartOwn): %v", err)
	}
	if got := len(app.Transactions()); got != 0 {
		t.Fatalf("Redo(StartOwn) left %d transaction(s); want 0", got)
	}
}

// TestCourierDoesNotRunUnrelatedPreexistingErrands verifies that a commit whose own workflow run
// has no waiting errands does not trigger pre-existing waiting errands from other runs, so Undo
// of the command restores the exact pre-command state without leaving posted bills behind.
func TestCourierDoesNotRunUnrelatedPreexistingErrands(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, 3, 18, 18, 0, 0, 0, time.UTC)
	today := time.Date(2026, 3, 18, 0, 0, 0, 0, time.UTC)

	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	app.SetClock(func() time.Time { return now })
	dev := new(household.Memory)
	host, err := New(app, Options{Device: dev, Settings: device.New(app, device.Options{})})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = host.Household.AddPerson(ctx, household.PersonDraft{ID: "m1", Name: "Alice", Role: domain.RoleOwner})
	_ = dev.Choose("m1")
	_, _ = host.Accounts.Add(ctx, accounts.Draft{
		ID:      "a-chk",
		Details: accountedit.Details{Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID, Opening: money.New(5000_00, "USD")},
	})
	_, _ = host.Categories.Add(ctx, categories.Draft{ID: "c-rent", Name: "Rent", Kind: categories.Spending})
	_, _ = host.Recurring.Add(ctx, recurring.Draft{
		ID: "rec-auto", Name: "Auto Rent", Amount: money.New(-1200_00, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: today, AccountID: "a-chk", CategoryID: "c-rent", PostsItself: true,
	})
	_, _ = host.Workflows.Add(ctx, workflows.Draft{
		ID: "wf-task", Name: "Task only", On: true,
		Start:   workflows.Start{Kind: workflows.StartManual},
		Actions: []workflows.Action{{Kind: workflows.ActionCreateTask, Title: "Just a task"}},
	})
	// Seed a pre-existing waiting errand from an earlier run directly in storage.
	if err := app.Store().PutWorkflowRun(workflow.Run{
		ID: "run-earlier", WorkflowID: "wf-task", At: now.Add(-time.Hour).Format(time.RFC3339),
		Matched: true, Event: workflow.TriggerManual,
		Effects: []workflow.Effect{{Kind: workflow.ActionPostRecurring, State: workflow.EffectWaiting}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.AfterReversal(); err != nil {
		t.Fatal(err)
	}

	ran, err := host.Workflows.Run(ctx, "wf-task", "press-1")
	if err != nil {
		t.Fatalf("Workflows.Run: %v", err)
	}
	if got := len(app.Transactions()); got != 0 {
		t.Fatalf("Workflows.Run with no errands triggered unrelated PostRecurring errand (%d txns)", got)
	}
	if _, err := host.Kernel.Undo(ctx, ran.Receipt); err != nil {
		t.Fatalf("Undo(Workflows.Run): %v", err)
	}
	if got := len(app.Transactions()); got != 0 {
		t.Fatalf("after Undo(Workflows.Run), got %d txns, want 0", got)
	}
}
