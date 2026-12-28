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

// "Open" shows a figure that does not work to somebody who may only look, and not the form that they
// are refused.
func TestAViewerOpensTheFigureAndNotItsForm(t *testing.T) {
	p := &page{}
	for _, kind := range []studio.TroubleKind{studio.BadFormula, studio.NoRate} {
		got := p.need(context.Background(), studio.Trouble{ID: "f1", Figure: true, Kind: kind}, false).Action.Href
		if want := showFigure("f1").href(); got != want {
			t.Errorf("%s: Open leads to %q, want %q", kind, got, want)
		}
	}
}
