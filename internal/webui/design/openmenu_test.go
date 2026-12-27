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

// In a RecordTable, an open row menu must rise above the sticky table heading instead of hiding
// behind it: the frame, cell, menu holder, and buttons holder all carry data-layer (lifted to z-index 3),
// and the sticky heading sits at z-index 2.
func TestRecordTableMenuLiesAboveHeading(t *testing.T) {
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.RecordTable(ctx, design.RecordTableOpts{
			Label: kit.Lit("Transactions"),
			Menus: true,
			Columns: []design.RecordColumn{
				{ID: "name", Title: kit.Lit("Name"), Part: design.NamePart},
				{ID: "amount", Title: kit.Lit("Amount"), Part: design.FigurePart, Sorts: true},
			},
			Rows: rx.Const([]design.Row{{
				ID:      "tx-1",
				Title:   "Coffee",
				Actions: []widgets.Action{{ID: "cat", Label: kit.Lit("Choose category")}},
				Menu:    []widgets.MenuEntry{{ID: "edit", Label: kit.Lit("Edit")}, {ID: "delete", Label: kit.Lit("Delete")}},
			}}),
		})
	})
	if found := s.QueryAll("[data-layer] [data-layer] [data-layer] button[aria-haspopup=menu]"); len(found) != 1 {
		t.Errorf("%d record-table menus are inside three marked layers (frame, cell, menu holder), want 1", len(found))
	}
	if found := s.QueryAll(`[data-layer] [data-layer] [data-layer][role="group"] button`); len(found) != 1 {
		t.Errorf("%d record-table row action groups are inside three marked layers, want 1", len(found))
	}
	mux := router.New()
	mux.Handle("/t", func(context.Context, *router.Context) h.Node { return h.Fragment() })
	page := testkit.RenderSSR(t, app.New(mux, app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/t")
	rendered := strings.ReplaceAll(page.CSS, " ", "")
	want := `[data-records]:not([data-plain="true"])theadth{position:sticky;inset-block-start:var(--bar-height,var(--fw-size-bar));z-index:2;`
	if !strings.Contains(rendered, want) {
		t.Errorf("sticky RecordTable heading must sit at z-index: 2 (below lifted open menu z-index: 3), missing %s", want)
	}
}
