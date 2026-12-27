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
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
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
