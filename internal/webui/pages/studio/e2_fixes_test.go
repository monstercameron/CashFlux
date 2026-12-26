// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package studio

import (
	"context"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
)

func TestStudioEditActionIDsAreDistinct(t *testing.T) {
	p := &page{}
	fix := p.need(context.Background(), studio.Trouble{ID: "f1", Figure: true, Kind: studio.BadFormula}, true)
	if fix.Action.ID != "fix-edit-f1" {
		t.Fatalf("need action ID = %q, want fix-edit-f1", fix.Action.ID)
	}
}
