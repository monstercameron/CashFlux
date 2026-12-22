// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// There is always one dock: in sight on a phone, and on a wide screen where the page puts it.
func TestDock(t *testing.T) {
	window, pressed, open := observers.NewMocks(), 0, rx.New(true)
	o := design.DockOpts{
		Words: rx.Const([]design.Sentence{overspent("Food")}), When: open.Get, Inside: true,
		Main: widgets.Action{ID: "share", Label: kit.Msg("t.move"), OnClick: func() { pressed++ }},
	}
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Page(observers.WithMocks(ctx, window), design.PageOpts{Title: kit.Msg("t.title"), Dock: &o, Body: func(ctx context.Context) h.Node {
			return h.Section(design.DockPart(ctx, o), h.P(h.T("The end.")))
		}})
	})
	if len(s.QueryAll(`section [data-dock][data-pinned="false"]`)) != 1 || len(s.QueryAll("[data-dock]")) != 1 {
		t.Error("on a wide screen the dock is not in its place in the page")
	}
	window.SetMediaQuery(ds.TallPhone, true)
	s.WaitFor("the dock in sight", func() bool {
		return len(s.QueryAll(`[data-page] [data-dock][data-pinned="true"]`)) == 1 && len(s.QueryAll("[data-dock]")) == 1
	})
	expect(t, s.QueryAll("[data-dock] p")[0].Text(), "Food is over.")
	s.Find("button", "Move money").Click()
	if pressed != 1 {
		t.Errorf("the button ran %d times", pressed)
	}
	open.Set(false)
	s.WaitFor("no dock", func() bool { return len(s.QueryAll("[data-dock]")) == 0 })
}
