// SPDX-License-Identifier: MIT

package workflows_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func emptyHousehold(t *testing.T) (*kerneltest.Fixture, workflows.API, workflows.OldAPI) {
	t.Helper()
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions, c.Invariants = workflows.Reactions(alone, nil), workflows.Invariants()
	})
	return f, workflows.New(f.Kernel, alone), workflows.NewOld(f.Kernel, alone)
}

func TestEmptyHouseholdNewAPI(t *testing.T) {
	f, api, _ := emptyHousehold(t)
	ctx := t.Context()

	p := lists(t, api)
	if !p.CanEdit || !p.Today.Equal(day(time.March, 18)) || len(p.On) != 0 || len(p.Off) != 0 || p.Next != nil || len(p.Failed) != 0 {
		t.Fatalf("empty Page: %+v", p)
	}
	if _, err := api.Workflow(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Workflow on empty household: %v", err)
	}
	if runs, err := api.Runs(ctx, 10); err != nil || len(runs.Runs) != 0 || runs.More {
		t.Errorf("Runs on empty household: %+v, %v", runs, err)
	}
	form := formOf(t, api, workflows.Seed{})
	if !form.CanEdit || form.Currency != "USD" || len(form.Accounts) != 0 || len(form.Categories) != 0 || len(form.Tags) != 0 || len(form.Ready) == 0 {
		t.Errorf("Form on empty household: %+v", form)
	}

	d := workflows.Draft{
		ID: "w1", Name: "Hello", On: true,
		Start:   workflows.Start{Kind: workflow.TriggerManual},
		Actions: []workflows.Action{{Kind: workflow.ActionNotify, Text: "Hi"}},
	}
	tried := must[workflows.Run](t)(api.Try(ctx, d))
	if tried.Failed || !tried.Matched {
		t.Fatalf("Try on empty household: %+v", tried)
	}
	same(t, "empty try", acts(tried), []string{"notify|would|Hi"})

	before := f.Store.Dump()
	added := must[kernel.Receipt](t)(api.Add(ctx, d))
	if _, err := f.Undo(ctx, added); err != nil || !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatalf("undo Add on empty household: %v", err)
	}

	if _, err := api.Edit(ctx, workflows.Edit{Draft: d, Stamp: "stale"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Edit on empty household: %v", err)
	}
	if _, err := api.SetOn(ctx, "missing", true); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("SetOn on empty household: %v", err)
	}
	if _, err := api.Remove(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Remove on empty household: %v", err)
	}
	if _, err := api.Run(ctx, "missing", "p1"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Run on empty household: %v", err)
	}
	if due, err := api.RunDue(ctx); err != nil || due.Changed() || len(due.Runs) != 0 {
		t.Errorf("RunDue on empty household: %+v, %v", due, err)
	}
}

func TestEmptyHouseholdOldAPI(t *testing.T) {
	f, _, old := emptyHousehold(t)
	ctx := t.Context()

	p := page(t, old)
	if !p.CanEdit || p.Currency != "USD" || len(p.Workflows) != 0 || len(p.Runs) != 0 || len(p.Accounts) != 0 || len(p.Categories) != 0 {
		t.Fatalf("empty OldPage: %+v", p)
	}
	d := workflows.OldDraft{
		ID: "w1", Name: "Hello", Enabled: true, Trigger: workflow.TriggerManual,
		Actions: []workflows.OldAction{{Kind: workflow.ActionNotify, Message: "Hi"}},
	}
	if chk, err := old.Check(ctx, d); err != nil || len(chk.Problems) != 0 {
		t.Errorf("Check on empty household: %+v, %v", chk, err)
	}
	if _, err := old.Preview(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Preview on empty household: %v", err)
	}
	if errands, err := old.Errands(ctx); err != nil || len(errands) != 0 {
		t.Errorf("Errands on empty household: %+v, %v", errands, err)
	}

	before := f.Store.Dump()
	added := must[kernel.Receipt](t)(old.Add(ctx, d))
	if _, err := f.Undo(ctx, added); err != nil || !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatalf("undo OldAPI.Add on empty household: %v", err)
	}
	preset := must[kernel.Receipt](t)(old.AddPreset(ctx, workflows.NewPreset{ID: "p1", PresetID: "monthly-reconciliation", Name: "Monthly"}))
	if _, err := f.Undo(ctx, preset); err != nil || !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatalf("undo OldAPI.AddPreset on empty household: %v", err)
	}
	sweep := must[kernel.Receipt](t)(old.SetSweep(ctx, workflows.Sweep{Enabled: false, Keep: usd(0)}))
	if _, err := f.Undo(ctx, sweep); err != nil || !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatalf("undo OldAPI.SetSweep on empty household: %v", err)
	}
	roundUp := must[kernel.Receipt](t)(old.SetRoundUp(ctx, workflows.RoundUp{Enabled: false, Step: 1}))
	if _, err := f.Undo(ctx, roundUp); err != nil || !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatalf("undo OldAPI.SetRoundUp on empty household: %v", err)
	}

	var invalid *kernel.InvalidError
	if _, err := old.AddSaving(ctx, workflows.SavingDraft{ID: "s1", Name: "Save", FromAccountID: "a", ToAccountID: "b", Amount: usd(100)}); !errors.As(err, &invalid) {
		t.Errorf("AddSaving on empty household: %v", err)
	}
	if _, err := old.Edit(ctx, d); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("OldAPI.Edit on empty household: %v", err)
	}
	if _, err := old.SetEnabled(ctx, "missing", true); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("OldAPI.SetEnabled on empty household: %v", err)
	}
	if rec, err := old.Remove(ctx, "missing"); err != nil || rec.Changed() {
		t.Errorf("OldAPI.Remove on empty household: %+v, %v", rec, err)
	}
	if _, err := old.Run(ctx, "r1", "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("OldAPI.Run on empty household: %v", err)
	}
	if due, err := old.RunDue(ctx); err != nil || due.Changed() || len(due.Runs) != 0 {
		t.Errorf("OldAPI.RunDue on empty household: %+v, %v", due, err)
	}
	if ran, err := old.Follow(ctx, workflows.Change{Event: workflow.TriggerGoalReached}); err != nil || ran.Changed() || len(ran.Runs) != 0 {
		t.Errorf("OldAPI.Follow on empty household: %+v, %v", ran, err)
	}
	if _, err := old.Begin(ctx, workflows.Errand{RunID: "missing"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("OldAPI.Begin on empty household: %v", err)
	}
	if _, err := old.Finish(ctx, workflows.Errand{RunID: "missing"}, ""); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("OldAPI.Finish on empty household: %v", err)
	}
}

func TestViewerRemainingQueries(t *testing.T) {
	f, api := members(t,
		flow("tip", workflow.TriggerManual, notify("Hi")),
		flow("ask", workflow.TriggerManual, does(workflow.Action{Kind: workflow.ActionAgentRun, Prompt: "Check?"})))
	old := workflows.NewOld(f.Kernel, alone)
	ctx := t.Context()

	must[workflows.Ran](t)(api.Run(ctx, "tip", "p1"))
	must[workflows.OldRan](t)(old.Run(ctx, "r-ask", "ask"))

	f.Identity.Become(domain.RoleViewer)

	if runs, err := api.Runs(ctx, 5); err != nil || len(runs.Runs) < 1 {
		t.Errorf("viewer API.Runs: %+v, %v", runs, err)
	}
	chk, err := old.Check(ctx, workflows.OldDraft{
		ID: "x", Name: "X", Trigger: workflow.TriggerManual,
		Actions: []workflows.OldAction{{Kind: workflow.ActionNotify, Message: "Hi"}},
	})
	if err != nil || len(chk.Problems) != 0 {
		t.Errorf("viewer OldAPI.Check: %+v, %v", chk, err)
	}
	if prev, err := old.Preview(ctx, "tip"); err != nil || !prev.Matched {
		t.Errorf("viewer OldAPI.Preview: %+v, %v", prev, err)
	}
	if errands, err := old.Errands(ctx); err != nil || len(errands) != 1 || errands[0].RunID != "r-ask" {
		t.Errorf("viewer OldAPI.Errands: %+v, %v", errands, err)
	}
}

func TestMissingUndosSettingsAndToggles(t *testing.T) {
	f, api := members(t, flow("hand", workflow.TriggerManual, notify("Hi")))
	old := workflows.NewOld(f.Kernel, alone)
	ctx := t.Context()

	before := f.Store.Dump()

	rec := must[kernel.Receipt](t)(api.SetOn(ctx, "hand", false))
	if _, err := f.Undo(ctx, rec); err != nil || !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatalf("undo API.SetOn: %v", err)
	}

	rec = must[kernel.Receipt](t)(old.SetEnabled(ctx, "hand", false))
	if _, err := f.Undo(ctx, rec); err != nil || !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatalf("undo OldAPI.SetEnabled: %v", err)
	}

	rec = must[kernel.Receipt](t)(old.AddPreset(ctx, workflows.NewPreset{ID: "p1", PresetID: "monthly-reconciliation", Name: "Monthly"}))
	if _, err := f.Undo(ctx, rec); err != nil || !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatalf("undo OldAPI.AddPreset: %v", err)
	}

	rec = must[kernel.Receipt](t)(old.SetSweep(ctx, workflows.Sweep{Enabled: true, FromAccountID: "checking", ToAccountID: "savings", Keep: usd(1000)}))
	if _, err := f.Undo(ctx, rec); err != nil || !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatalf("undo OldAPI.SetSweep: %v", err)
	}

	rec = must[kernel.Receipt](t)(old.SetRoundUp(ctx, workflows.RoundUp{Enabled: true, FromAccountID: "checking", ToAccountID: "savings", Step: 5}))
	if _, err := f.Undo(ctx, rec); err != nil || !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatalf("undo OldAPI.SetRoundUp: %v", err)
	}
}

func TestMissingUndosRunsAndErrands(t *testing.T) {
	f, old := household(t,
		flow("hand", workflow.TriggerManual, todo("Check")),
		flow("due", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.March, 18)), todo("Monthly")),
		flow("goal", workflow.TriggerGoalReached, todo("Celebrate")),
		flow("ask", workflow.TriggerManual, does(workflow.Action{Kind: workflow.ActionAgentRun, Prompt: "Look?"})))
	ctx := t.Context()

	beforeRun := f.Store.Dump()
	ran := must[workflows.OldRan](t)(old.Run(ctx, "r1", "hand"))
	if _, err := f.Undo(ctx, ran.Receipt); err != nil || !reflect.DeepEqual(f.Store.Dump(), beforeRun) {
		t.Fatalf("undo OldAPI.Run: %v", err)
	}

	beforeFollow := f.Store.Dump()
	followed := must[workflows.OldRan](t)(old.Follow(ctx, workflows.Change{Event: workflow.TriggerGoalReached}))
	if !followed.Changed() {
		t.Fatal("OldAPI.Follow changed nothing")
	}
	if _, err := f.Undo(ctx, followed.Receipt); err != nil || !reflect.DeepEqual(f.Store.Dump(), beforeFollow) {
		t.Fatalf("undo OldAPI.Follow: %v", err)
	}

	due := must[workflows.OldRan](t)(old.RunDue(ctx))
	if !due.Changed() || len(due.Runs) != 1 {
		t.Fatalf("OldAPI.RunDue: %+v", due)
	}
	if _, err := f.Undo(ctx, due.Receipt); err != nil {
		t.Fatalf("undo OldAPI.RunDue: %v", err)
	}
	if len(kerneltest.All(t, f, kernel.Tasks)) != 0 || len(kerneltest.All(t, f, kernel.WorkflowRuns)) != 0 {
		t.Error("undo OldAPI.RunDue left tasks or runs behind")
	}
	if again := must[workflows.OldRan](t)(old.RunDue(ctx)); len(again.Runs) != 0 || len(kerneltest.All(t, f, kernel.Tasks)) != 0 {
		t.Errorf("undone OldAPI.RunDue ran again on the same day: %+v", again.Runs)
	}

	must[workflows.OldRan](t)(old.Run(ctx, "r-ask", "ask"))
	errands := must[[]workflows.Errand](t)(old.Errands(ctx))
	if len(errands) != 1 {
		t.Fatalf("expected 1 errand, got %+v", errands)
	}
	beforeBegin := f.Store.Dump()
	begun := must[kernel.Receipt](t)(old.Begin(ctx, errands[0]))
	beforeFinish := f.Store.Dump()
	done := must[kernel.Receipt](t)(old.Finish(ctx, errands[0], ""))
	if _, err := f.Undo(ctx, done); err != nil || !reflect.DeepEqual(f.Store.Dump(), beforeFinish) {
		t.Fatalf("undo OldAPI.Finish: %v", err)
	}
	if _, err := f.Undo(ctx, begun); err != nil || !reflect.DeepEqual(f.Store.Dump(), beforeBegin) {
		t.Fatalf("undo OldAPI.Begin: %v", err)
	}
}

func TestCommitErrorsNewAPI(t *testing.T) {
	f, api := members(t, flow("hand", workflow.TriggerManual, notify("Hi")))
	ctx := t.Context()

	form := formOf(t, api, workflows.Seed{WorkflowID: "hand"})
	form.Draft.Name = "Renamed"

	diskFull := errors.New("disk full")
	before := f.Store.Dump()
	f.Store.FailCommits(diskFull)

	errs := map[string]error{}
	_, errs["Add"] = api.Add(ctx, workflows.Draft{
		ID: "n1", Name: "New", On: true,
		Start:   workflows.Start{Kind: workflow.TriggerManual},
		Actions: []workflows.Action{{Kind: workflow.ActionNotify, Text: "Hi"}},
	})
	_, errs["Edit"] = api.Edit(ctx, workflows.Edit{Draft: form.Draft, Stamp: form.Stamp})
	_, errs["SetOn"] = api.SetOn(ctx, "hand", false)
	_, errs["Remove"] = api.Remove(ctx, "hand")
	_, errs["Run"] = api.Run(ctx, "hand", "p1")

	f.Store.FailCommits(nil)

	for name, err := range errs {
		if !errors.Is(err, diskFull) {
			t.Errorf("API.%s commit error: got %v, want diskFull", name, err)
		}
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Error("failed commits modified store")
	}
}
