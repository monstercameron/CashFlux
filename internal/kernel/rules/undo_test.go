// SPDX-License-Identifier: MIT

package rules_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
)

// When one of the transactions was changed or deleted since, undoing a pass says so and changes nothing:
// the others keep the category that the rule gave them, and what was deleted does not come back (#424).
func TestUndoAfterATransactionWasChangedOrDeleted(t *testing.T) {
	for name, since := range map[string]func(tx *kernel.Tx, was domain.Transaction) error{
		"deleted": func(tx *kernel.Tx, was domain.Transaction) error {
			_, err := kernel.Delete(tx, kernel.Transactions, was.ID)
			return err
		},
		"another category": func(tx *kernel.Tx, was domain.Transaction) error {
			was.CategoryID = "pay"
			return kernel.Put(tx, kernel.Transactions, was)
		},
		"only another note": func(tx *kernel.Tx, was domain.Transaction) error {
			was.Desc += ", with Ana"
			return kernel.Put(tx, kernel.Transactions, was)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := household(t)
			for _, id := range []string{"one", "two", "three"} {
				kerneltest.Seed(t, f, kernel.Transactions, spent(id, today, "Uber trip", "", 1200))
			}
			receipt := must[kernel.Receipt](t)(api.FilePast(t.Context(), rules.Past{How: rules.Fill}))
			for _, id := range []string{"one", "two", "three"} {
				if got := stored(t, f, id).CategoryID; got == "" {
					t.Fatalf("%s got no category", id)
				}
			}
			if _, err := f.Do(t.Context(), kernel.Command{Name: "test.since", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				was, err := kernel.Require(tx, kernel.Transactions, "two")
				if err != nil {
					return err
				}
				return since(tx, was)
			}}); err != nil {
				t.Fatal(err)
			}
			before := f.Store.Dump()
			if _, err := f.Undo(t.Context(), receipt); !errors.Is(err, kernel.ErrConflict) {
				t.Errorf("got %v, want ErrConflict", err)
			}
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Error("an undo that was refused changed something")
			}
		})
	}
}
