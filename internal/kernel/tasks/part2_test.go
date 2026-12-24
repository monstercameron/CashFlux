// SPDX-License-Identifier: MIT

package tasks_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
)

// TestEveryCommandPart2 checks error, viewer, Undo, and empty-household handling for all fifteen
// commands of tasks.
func TestEveryCommandPart2(t *testing.T) {
	ctx := t.Context()

	// Empty household checks for all 15 commands.
	ef := kerneltest.New(t)
	eapi := tasks.New(ef.Kernel)
	if p := show(t, eapi, tasks.View{}); p.Standing != tasks.Empty {
		t.Fatalf("empty standing = %q", p.Standing)
	}
	ebefore := ef.Store.Dump()
	rAdd, err := eapi.Add(ctx, tasks.Draft{ID: "t1", Fields: tasks.Fields{Title: "First"}})
	if err != nil {
		t.Fatalf("empty Add: %v", err)
	}
	if _, err := ef.Undo(ctx, rAdd); err != nil || !reflect.DeepEqual(ebefore, ef.Store.Dump()) {
		t.Fatalf("empty Undo Add: %v", err)
	}
	lists, err := eapi.Checklists(ctx)
	if err != nil || len(lists) == 0 {
		t.Fatalf("Checklists: %v", err)
	}
	steps := make([]string, len(lists[0].Steps))
	for i := range steps {
		steps[i] = "Step"
	}
	cl, err := eapi.AddChecklist(ctx, tasks.ChecklistDraft{ID: "cl1", Key: lists[0].Key, Title: "List", Steps: steps})
	if err != nil {
		t.Fatalf("empty AddChecklist: %v", err)
	}
	if _, err := ef.Undo(ctx, cl.Receipt); err != nil || !reflect.DeepEqual(ebefore, ef.Store.Dump()) {
		t.Fatalf("empty Undo AddChecklist: %v", err)
	}
	for name, run := range map[string]func() error{
		"Edit": func() error {
			_, err := eapi.Edit(ctx, tasks.Edit{ID: "none", Fields: tasks.Fields{Title: "X"}})
			return err
		},
		"Complete":         func() error { _, err := eapi.Complete(ctx, "none"); return err },
		"Reopen":           func() error { _, err := eapi.Reopen(ctx, "none"); return err },
		"Remove":           func() error { _, err := eapi.Remove(ctx, "none"); return err },
		"Prioritize":       func() error { _, err := eapi.Prioritize(ctx, tasks.High, "none"); return err },
		"Assign":           func() error { _, err := eapi.Assign(ctx, "", "none"); return err },
		"Reschedule":       func() error { _, err := eapi.Reschedule(ctx, tasks.Today, "none"); return err },
		"RescheduleTo":     func() error { _, err := eapi.RescheduleTo(ctx, day(time.March, 20), "none"); return err },
		"Move":             func() error { _, err := eapi.Move(ctx, "none", "none2"); return err },
		"AcceptSuggestion": func() error { _, err := eapi.AcceptSuggestion(ctx, "stale:none", "s1", "Check"); return err },
		"RemoveView":       func() error { _, err := eapi.RemoveView(ctx, "none"); return err },
	} {
		if err := run(); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("empty %s: got %v, want ErrNotFound", name, err)
		}
	}
	rDis, err := eapi.DismissSuggestion(ctx, "stale:none")
	if err != nil {
		t.Fatalf("empty DismissSuggestion: %v", err)
	}
	if _, err := ef.Undo(ctx, rDis); err != nil || !reflect.DeepEqual(ebefore, ef.Store.Dump()) {
		t.Fatalf("empty Undo DismissSuggestion: %v", err)
	}
	rView, err := eapi.SaveView(ctx, "mine", tasks.View{})
	if err != nil {
		t.Fatalf("empty SaveView: %v", err)
	}
	if _, err := ef.Undo(ctx, rView); err != nil || !reflect.DeepEqual(ebefore, ef.Store.Dump()) {
		t.Fatalf("empty Undo SaveView: %v", err)
	}

	// Undo + Viewer + FailCommits for remaining commands (Edit, Reopen, RescheduleTo, Move, AcceptSuggestion, SaveView, RemoveView).
	f, api := household(t, task("weekly", due(today)))
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "stale", Name: "Old card", Type: domain.TypeCreditCard, Currency: "USD", BalanceAsOf: day(time.January, 1)})
	undoCheck := func(name string, receipt kernel.Receipt, before map[string]map[string]string) {
		t.Helper()
		if _, err := f.Kernel.Undo(ctx, receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Fatalf("%s Undo did not restore store: %v", name, err)
		}
	}

	det, err := api.Open(ctx, "van")
	if err != nil {
		t.Fatal(err)
	}
	det.Title = "Rent bigger van"
	before := f.Store.Dump()
	r, err := api.Edit(ctx, det.Edit)
	if err != nil {
		t.Fatal(err)
	}
	undoCheck("Edit", r, before)

	before = f.Store.Dump()
	out, err := api.Reopen(ctx, "boxes")
	if err != nil {
		t.Fatal(err)
	}
	undoCheck("Reopen", out.Receipt, before)

	before = f.Store.Dump()
	out, err = api.RescheduleTo(ctx, day(time.March, 25), "van")
	if err != nil {
		t.Fatal(err)
	}
	undoCheck("RescheduleTo", out.Receipt, before)

	before = f.Store.Dump()
	r, err = api.Move(ctx, "weekly", "move")
	if err != nil {
		t.Fatal(err)
	}
	undoCheck("Move", r, before)

	before = f.Store.Dump()
	r, err = api.AcceptSuggestion(ctx, "stale:stale", "acc-s1", "Confirm Old card")
	if err != nil {
		t.Fatal(err)
	}
	undoCheck("AcceptSuggestion", r, before)

	if _, err := api.SaveView(ctx, "v1", tasks.View{Lens: tasks.Overdue}); err != nil {
		t.Fatal(err)
	}
	before = f.Store.Dump()
	r, err = api.RemoveView(ctx, "v1")
	if err != nil {
		t.Fatal(err)
	}
	undoCheck("RemoveView", r, before)

	// Guard checks for RescheduleTo (viewer forbidden) and SaveView/RemoveView (stranger forbidden + FailCommits).
	snap := f.Store.Dump()
	f.Identity.Become(domain.RoleViewer)
	if _, err := api.RescheduleTo(ctx, day(time.March, 25), "van"); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("viewer RescheduleTo: got %v, want ErrForbidden", err)
	}
	f.Identity.Become("stranger")
	if _, err := api.SaveView(ctx, "v2", tasks.View{}); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("stranger SaveView: got %v, want ErrForbidden", err)
	}
	if _, err := api.RemoveView(ctx, "v1"); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("stranger RemoveView: got %v, want ErrForbidden", err)
	}
	f.Identity.Become(domain.RoleOwner)
	f.Store.FailCommits(errors.New("disk full"))
	if _, err := api.RescheduleTo(ctx, day(time.March, 25), "van"); err == nil {
		t.Error("RescheduleTo failed commit returned nil")
	}
	if _, err := api.RemoveView(ctx, "v1"); err == nil {
		t.Error("RemoveView failed commit returned nil")
	}
	f.Store.FailCommits(nil)
	if !reflect.DeepEqual(snap, f.Store.Dump()) {
		t.Fatal("refused or failed command changed store")
	}
}
