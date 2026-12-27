// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

const wideRows = "@container (min-width: 37rem)"

func rulesOfRow(t *testing.T, row design.Row) func(element, condition string) string {
	t.Helper()
	return rulesOf(t, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Records"), Rows: rx.Const([]design.Row{row})})
	})
}

// A notification with a title and a button only was 70 px high at 1440, because the button had a line of its own.
func TestTheButtonOfAShortRowStandsBesideItsTitleInAWideList(t *testing.T) {
	rules := rulesOfRow(t, design.Row{ID: "bills", Title: "7 bills are coming up", Actions: []widgets.Action{action("show", "Show them", nil)}})
	// Without a figure at the edge nothing else says where the button goes.
	if got := rules(`<div[^>]*data-under-title="true"[^>]*>`, wideRows); !strings.Contains(got, "align-self:center;grid-row:1/3;") {
		t.Errorf("in a wide list it has these rules: %q", got)
	}
}
