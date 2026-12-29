// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// Files that nothing uses any more had "Delete" on every line in the look of the main button.
func TestAListDrawsNoMainButtonOnItsLines(t *testing.T) {
	looks := map[int]string{}
	for _, count := range []int{1, 2} {
		rows := numbered(count)
		for i := range rows {
			rows[i].Actions = []widgets.Action{{ID: "delete", Label: kit.Lit("Delete")}}
		}
		s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Files"), Rows: rx.Const(rows)})
		})
		looks[count], _ = s.QueryAll(`[data-control="action-delete"]`)[0].Attr("class")
	}
	if looks[1] == looks[2] {
		t.Error("with two lines both have the look of the main button")
	}
}
