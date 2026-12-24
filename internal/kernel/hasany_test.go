// SPDX-License-Identifier: MIT

package kernel_test

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestHasAny(t *testing.T) {
	ctx := t.Context()

	t.Run("empty and non-empty raw then checked then decoded", func(t *testing.T) {
		f := kerneltest.New(t)
		got, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (bool, error) {
			return kernel.HasAny(r, kernel.Tasks)
		})
		if err != nil || got {
			t.Fatalf("empty HasAny = (%v, %v), want (false, nil)", got, err)
		}
		f.Store.Write(t, kernel.Tasks.Table(), "t1", domain.Task{ID: "t1", Title: "Pay rent"})
		for i := range 2 {
			got, err = kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (bool, error) {
				return kernel.HasAny(r, kernel.Tasks)
			})
			if err != nil || !got {
				t.Fatalf("pass %d HasAny = (%v, %v), want (true, nil)", i, got, err)
			}
		}
		got, err = kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (bool, error) {
			if _, err := kernel.List(r, kernel.Tasks); err != nil {
				return false, err
			}
			return kernel.HasAny(r, kernel.Tasks)
		})
		if err != nil || !got {
			t.Fatalf("decoded HasAny = (%v, %v), want (true, nil)", got, err)
		}
	})

	t.Run("unreadable record errors every time", func(t *testing.T) {
		f := kerneltest.New(t)
		f.Unreadable("corrupt task")
		f.Store.Write(t, kernel.Tasks.Table(), "bad", 1)
		for i := range 2 {
			_, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (bool, error) {
				return kernel.HasAny(r, kernel.Tasks)
			})
			if err == nil {
				t.Fatalf("pass %d: expected unreadable error, got nil", i)
			}
		}
	})

	t.Run("staged add and delete inside Tx", func(t *testing.T) {
		f := kerneltest.New(t)
		var afterAdd, afterDel bool
		_, err := f.Kernel.Do(ctx, kernel.Command{
			Name:  "test.hasany",
			Needs: kernel.EditRecords,
			Plan: func(tx *kernel.Tx) error {
				if err := kernel.Put(tx, kernel.Tasks, domain.Task{ID: "t1", Title: "One"}); err != nil {
					return err
				}
				var err error
				if afterAdd, err = kernel.HasAny(tx, kernel.Tasks); err != nil {
					return err
				}
				if _, err := kernel.Delete(tx, kernel.Tasks, "t1"); err != nil {
					return err
				}
				afterDel, err = kernel.HasAny(tx, kernel.Tasks)
				if err != nil {
					return err
				}
				return errors.New("rollback")
			},
		})
		if err == nil {
			t.Fatal("expected rollback error")
		}
		if !afterAdd || afterDel {
			t.Fatalf("staged HasAny add=%v del=%v, want true/false", afterAdd, afterDel)
		}
	})
}
