// SPDX-License-Identifier: MIT

package kernel

import (
	"context"
	"errors"
	"testing"
)

// A query stops between two long things when its reader left. A command goes on, because everything else
// waits for it and it has to end as a whole.
func TestTurnStopsAQueryButNoCommand(t *testing.T) {
	k := newChunkKernel(t, newChunkMemStorage(1, numbered(1)))
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	_, err := Query(ctx, k, func(r Reader) (int, error) {
		if err := Turn(r); err != nil {
			t.Errorf("a reader who is still there: %v", err)
		}
		leave()
		return 0, Turn(r)
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("a reader who left got %v, want %v", err, context.Canceled)
	}

	ctx, leave = context.WithCancel(t.Context())
	defer leave()
	planned := false
	_, _ = k.Do(ctx, Command{Name: "test.turn", Needs: EditRecords, Plan: func(tx *Tx) error {
		leave()
		planned = true
		if err := Turn(tx); err != nil {
			t.Errorf("a command was held up: %v", err)
		}
		return nil
	}})
	if !planned {
		t.Error("the command never ran")
	}
}
