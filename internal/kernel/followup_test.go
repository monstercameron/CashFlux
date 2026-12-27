// SPDX-License-Identifier: MIT

package kernel_test

import (
	"context"
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

type observerFunc func(context.Context, kernel.Receipt)

func (f observerFunc) Committed(ctx context.Context, r kernel.Receipt) { f(ctx, r) }

// TestObserversCannotWriteOnUndoRedoOrWhole verifies that kernel.notify blocks any observer write
// (even through context.WithoutCancel) on Undo, Redo, and Whole commits, and that kernel.AfterEdit
// delivers only ordinary commits.
func TestObserversCannotWriteOnUndoRedoOrWhole(t *testing.T) {
	ctx := t.Context()
	var k *kernel.Kernel
	var writeErrs []error
	var afterEditSeen []string

	rogue := observerFunc(func(obsCtx context.Context, r kernel.Receipt) {
		if r.Command == "test.side-effect" {
			return
		}
		_, err := k.Do(context.WithoutCancel(obsCtx), put("test.side-effect", category("rogue-"+r.Command, "Rogue")))
		if err != nil {
			writeErrs = append(writeErrs, err)
		}
	})
	wrapped := kernel.AfterEdit(observerFunc(func(_ context.Context, r kernel.Receipt) {
		afterEditSeen = append(afterEditSeen, r.Command)
	}))

	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Observers = []kernel.Observer{rogue, wrapped}
	})
	k = f.Kernel

	rec, err := k.Do(ctx, put("test.add", category("c1", "Food")))
	if err != nil {
		t.Fatal(err)
	}
	if len(writeErrs) != 0 || len(afterEditSeen) == 0 || afterEditSeen[0] != "test.add" {
		t.Fatalf("ordinary commit: errs=%v seen=%v", writeErrs, afterEditSeen)
	}

	beforeSeen := len(afterEditSeen)
	undoRec, err := k.Undo(ctx, rec)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := k.Undo(ctx, undoRec); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Do(ctx, kernel.Command{
		Name: "test.whole", Needs: kernel.EditRecords, Whole: true,
		Plan: func(tx *kernel.Tx) error { return kernel.Put(tx, kernel.Categories, category("c2", "Whole")) },
	}); err != nil {
		t.Fatal(err)
	}
	if len(writeErrs) != 3 {
		t.Fatalf("expected 3 blocked observer writes (Undo, Redo, Whole), got %d: %v", len(writeErrs), writeErrs)
	}
	for i, err := range writeErrs {
		if !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("writeErrs[%d] = %v, want ErrForbidden", i, err)
		}
	}
	if len(afterEditSeen) != beforeSeen {
		t.Fatalf("AfterEdit fired on Undo/Redo/Whole: %v", afterEditSeen[beforeSeen:])
	}
}
