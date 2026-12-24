// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// The menu of a row in a tile lies above the next row and the next tile only when everything around it
// that is a layer of its own is lifted: its place in the row, the row, the list, the tile and the board.
func TestEveryLayerAroundAMenuIsMarked(t *testing.T) {
	list := func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Bills"), Plain: true, Rows: rx.Const([]design.Row{
			{ID: "rent", Title: "Rent", Menu: []widgets.MenuEntry{{ID: "pay", Label: kit.Lit("Pay")}}}})})
	}
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Board(ctx, design.BoardOpts{
			Label: kit.Lit("Board"), Tiles: rx.Const([]design.Placed{{ID: "bills", Size: design.TileHalf}}),
			Tile: func(context.Context, string) design.Tile { return design.Tile{Title: kit.Lit("Bills"), Body: list} },
		})
	})
	if found := s.QueryAll("[data-layer] [data-layer] [data-layer] [data-layer] [data-layer] button[aria-haspopup=menu]"); len(found) != 1 {
		t.Errorf("%d menus are inside five marked layers, want 1", len(found))
	}
}

// The rule that lifts them asks for what the button of an open menu says of itself.
func TestAnOpenMenuLiftsWhatIsAroundIt(t *testing.T) {
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Bills"), Rows: rx.Const([]design.Row{
			{ID: "rent", Title: "Rent", Menu: []widgets.MenuEntry{{ID: "pay", Label: kit.Lit("Pay")}}}})})
	})
	const open = `[aria-haspopup="menu"][aria-expanded="true"]`
	if found := s.QueryAll(open); len(found) != 0 {
		t.Fatalf("%d menus are open before one is opened", len(found))
	}
	s.QueryAll("button[aria-haspopup=menu]")[0].Click()
	if found := s.QueryAll("[data-layer] " + open); len(found) != 1 {
		t.Errorf("%d buttons say that their menu is open, want 1", len(found))
	}
	mux := router.New()
	mux.Handle("/t", func(context.Context, *router.Context) h.Node { return h.Fragment() })
	page := testkit.RenderSSR(t, app.New(mux, app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/t")
	css := strings.ReplaceAll(page.CSS, " ", "")
	for rule, does := range map[string]string{
		"[data-layer]:has(" + open + "){position:relative;z-index:3":                                                  "lifts the layers around an open menu",
		":root:has([data-layer]" + open + `):is([data-bottom-bar],[data-dock][data-pinned="true"]){visibility:hidden`: "hides the bar and the dock that would cover the menu's end",
	} {
		if !strings.Contains(css, rule) {
			t.Errorf("no rule %s", does)
		}
	}
}
