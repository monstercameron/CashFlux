// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// What the kernel filled in is no choice of anybody, so the page says whether the fold is open.
func TestThePageSaysWhetherAFoldStartsOpen(t *testing.T) {
	for _, open := range []bool{false, true} {
		days, store := 30, &saver{}
		s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
			return design.Editor(ctx, design.EditorOpts[record]{
				Initial: record{Days: &days}, Save: store.save, SaveLabel: kit.Lit("Save"), Saved: kit.Lit("Saved"), Close: store.close,
				Fields: func(m *validate.TypedForm[record]) []widgets.FormField[record] {
					return design.FoldOpen(kit.Lit("More choices"), open,
						design.NumberInput(m, field("days", "Days"), func(r record) *int { return r.Days }, func(r *record, v *int) { r.Days = v }))
				},
			})
		})
		if said, _ := s.Find("button", "More choices").Attr("aria-expanded"); (said == "true") != open {
			t.Errorf("asked for open %v, it says %q", open, said)
		}
	}
}
