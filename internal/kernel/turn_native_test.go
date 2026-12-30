// SPDX-License-Identifier: MIT

//go:build !(js && wasm)

package kernel_test

import (
	"context"
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// TestAQuestionStopsAtATurnThatFails holds outside a browser, where each chunk of work gives a turn. In a
// browser turns come by the clock, and one that cannot be given holds nobody up (see yield_wasm.go).
func TestAQuestionStopsAtATurnThatFails(t *testing.T) {
	wrong, turns := errors.New("enough"), 0
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.GiveTurn = func(context.Context) error {
			if turns++; turns > 1 {
				return wrong
			}
			return nil
		}
	})
	_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
		if err := kernel.Turn(r); err != nil {
			t.Errorf("the first turn: %v", err)
		}
		return 0, kernel.Turn(r)
	})
	if !errors.Is(err, wrong) || turns != 2 {
		t.Errorf("a question went on after a turn that failed: %v after %d turns", err, turns)
	}
}
