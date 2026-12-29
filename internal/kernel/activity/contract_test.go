// SPDX-License-Identifier: MIT

package activity_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// TestAllCommandsErrorViewerUndoAndEmptyHousehold verifies the Part 2 contract for activity:
// viewer denial (ErrForbidden), error rejection without partial writes, exact Undo restore,
// and clean behavior (no panic) on an empty household for every query and command.
func TestAllCommandsErrorViewerUndoAndEmptyHousehold(t *testing.T) {
	ctx := t.Context()

	t.Run("viewer denied on Undo", func(t *testing.T) {
		f := newFixture(t)
		added := write(f, "transactions.add", kernel.Transactions, shopping("t", "Whole Foods", -8420))
		stamp := f.plan(added).Stamp
		f.Identity.Become(domain.RoleViewer)
		before := f.Store.Dump()

		p, err := f.area.Page(ctx, activity.View{})
		if err != nil {
			t.Fatalf("Page: %v", err)
		}
		if p.CanEdit {
			t.Error("viewer Page.CanEdit = true, want false")
		}
		if _, err := f.area.Undo(ctx, added, stamp); !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("Undo: got %v, want ErrForbidden", err)
		}
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Error("viewer Undo mutated the store")
		}
	})

	t.Run("errors leave store unchanged on Undo", func(t *testing.T) {
		f := newFixture(t)
		added := write(f, "transactions.add", kernel.Transactions, shopping("t", "Whole Foods", -8420))
		finalID := f.do(kernel.Command{Name: "backup.restore", Needs: kernel.EditRecords, Final: "test.final", Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Transactions, shopping("f", "Final", -100))
		}})
		finalStamp := f.plan(finalID).Stamp
		before := f.Store.Dump()

		if _, err := f.area.Undo(ctx, "gone", "x"); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("Undo unknown: got %v, want ErrNotFound", err)
		}
		if _, err := f.area.Undo(ctx, added, "wrong-stamp"); !errors.Is(err, kernel.ErrConflict) {
			t.Errorf("Undo stale stamp: got %v, want ErrConflict", err)
		}
		if _, err := f.area.Undo(ctx, finalID, finalStamp); !errors.Is(err, kernel.ErrInvalid) || code(err) != activity.ProblemBlocked {
			t.Errorf("Undo blocked: got %v, want ProblemBlocked", err)
		}
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Error("failed Undo calls mutated the store")
		}
	})

	t.Run("undo restores exact store on Undo", func(t *testing.T) {
		f := newFixture(t)
		beforeWrite := f.Store.Dump()
		added := write(f, "transactions.add", kernel.Transactions, shopping("t", "Whole Foods", -8420))
		afterWrite := f.Store.Dump()

		receipt, err := f.area.Undo(ctx, added, f.plan(added).Stamp)
		if err != nil {
			t.Fatalf("Undo: %v", err)
		}
		if !receipt.Changed() {
			t.Fatal("Undo: expected receipt.Changed() == true")
		}
		if !reflect.DeepEqual(beforeWrite, f.Store.Dump()) {
			t.Error("Undo did not restore pre-command store state")
		}
		if _, err := f.Undo(ctx, receipt); err != nil {
			t.Fatalf("kernel.Undo of activity.Undo: %v", err)
		}
		if !reflect.DeepEqual(afterWrite, f.Store.Dump()) {
			t.Error("kernel.Undo of activity.Undo did not restore pre-Undo store state")
		}
	})

	t.Run("empty household queries and Undo", func(t *testing.T) {
		f := kerneltest.New(t)
		api := activity.New(f.Kernel)
		before := f.Store.Dump()

		p, err := api.Page(ctx, activity.View{})
		if err != nil {
			t.Fatalf("Page: %v", err)
		}
		if len(p.Days) != 0 || p.Matching != 0 || !reflect.DeepEqual(p.Opening, activity.Opening{}) || len(p.Lately) != 28 || !p.CanEdit {
			t.Errorf("Page on empty household: got %+v", p)
		}
		if _, err := api.Change(ctx, "gone"); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("Change: got %v, want ErrNotFound", err)
		}
		if _, err := api.Plan(ctx, "gone"); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("Plan: got %v, want ErrNotFound", err)
		}
		if _, err := api.Undo(ctx, "gone", "x"); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("Undo: got %v, want ErrNotFound", err)
		}
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Error("empty-household calls mutated the store")
		}
	})
}
