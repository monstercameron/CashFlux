// SPDX-License-Identifier: MIT

package kernel_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Somebody pastes a whole file into a name. The record could be saved, but no longer sent to another device.
func TestATextLongerThanAnyNoteIsRefused(t *testing.T) {
	f := kerneltest.New(t)
	fits, long := strings.Repeat("ü", 100_000), strings.Repeat("ü", 100_001)
	put := func(write func(*kernel.Tx) error) error {
		_, err := f.Do(t.Context(), kernel.Command{Name: "test.text", Needs: kernel.EditRecords, Plan: write})
		return err
	}
	for name, c := range map[string]struct {
		refused bool
		write   func(*kernel.Tx) error
	}{
		"a title": {true, func(tx *kernel.Tx) error { return kernel.Put(tx, kernel.Tasks, domain.Task{ID: "t", Title: long}) }},
		"a tag": {true, func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "x", Tags: []string{"a", long}})
		}},
		"an own field": {true, func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Tasks, domain.Task{ID: "t", Custom: map[string]any{"a": long}})
		}},
		"a long note": {false, func(tx *kernel.Tx) error { return kernel.Put(tx, kernel.Tasks, domain.Task{ID: "t", Notes: fits}) }},
		"a read answer": {false, func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.SavedInsights, domain.SavedInsight{ID: "s", Text: long})
		}},
	} {
		err := put(c.write)
		var invalid *kernel.InvalidError
		if refused := errors.As(err, &invalid) && invalid.Problems[0].Code == kernel.ProblemLong; refused != c.refused || !refused && err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	// One that is there from an earlier version does not stop another change.
	old := domain.Task{ID: "old", Title: long}
	kerneltest.Seed(t, f, kernel.Tasks, old)
	old.Notes = "call them"
	if err := put(func(tx *kernel.Tx) error { return kernel.Put(tx, kernel.Tasks, old) }); err != nil {
		t.Errorf("a task with a long title already: %v", err)
	}
}
