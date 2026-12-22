// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// maxRows is how many records a tile lists. The rest is one press away, on the page behind it.
const maxRows = 5

// tile is one view on the household, with the page behind it.
type tile struct {
	id, href string
	// on reports that the person has the tile on their page.
	on   func(dashboard.Tiles) bool
	rows func(context.Context, dashboard.Page) []design.Row
}

// The texts of a tile are web.dashboard.<id>.title, .all for its link and .none while it is empty.
var tiles = []tile{
	{"bills", "/recurring", func(t dashboard.Tiles) bool { return t.Bills != nil }, billRows},
	{"budgets", "/budgets", func(t dashboard.Tiles) bool { return t.Budgets != nil }, budgetRows},
	{"recent", "/transactions", func(t dashboard.Tiles) bool { return t.Recent != nil }, recentRows},
	{"todo", "/todo", func(t dashboard.Tiles) bool { return t.Tasks != nil }, taskRows},
	{"accounts", "/accounts", func(t dashboard.Tiles) bool { return t.Accounts != nil }, accountRows},
	{"forecast", "/planning", func(t dashboard.Tiles) bool { return t.Forecast != nil }, forecastRows},
	{"worth", "/networth", func(t dashboard.Tiles) bool { return t.Worth != nil }, worthRows},
}

// tiles shows the tiles the person has. They are laid out again when one comes or goes.
func (p *home) tiles(context.Context) h.Node {
	return h.Key(design.Field(p.data, shown), func(ctx context.Context, ids string) h.Node {
		var items []widgets.GridItem
		for _, tile := range tiles {
			if slices.Contains(strings.Fields(ids), tile.id) {
				items = append(items, widgets.GridItem{Body: func(ctx context.Context) h.Node { return p.tile(ctx, tile) }})
			}
		}
		return widgets.Grid(ctx, widgets.GridOpts{Columns: 2, Items: items})
	})
}

func shown(s dashboard.Page) string {
	var ids []string
	for _, tile := range tiles {
		if tile.on(s.Tiles) {
			ids = append(ids, tile.id)
		}
	}
	return strings.Join(ids, " ")
}

func (p *home) tile(ctx context.Context, tile tile) h.Node {
	key := "web.dashboard." + tile.id
	return widgets.Panel(ctx, widgets.PanelOpts{
		Title: kit.Msg(key + ".title"), HeadingLevel: 2,
		HeaderActions: []widgets.Action{{ID: "all-" + tile.id, Label: kit.Msg(key + ".all"), Variant: kit.Ghost, Href: tile.href}},
		Body: func(ctx context.Context) h.Node {
			none := design.Field(p.data, func(s dashboard.Page) bool { return len(tile.rows(ctx, s)) == 0 })
			return h.IfElse(none,
				func(ctx context.Context) h.Node { return h.P(kit.Msg(key + ".none").Node(ctx)) },
				func(ctx context.Context) h.Node { return p.rows(ctx, key+".title", tile.rows) })
		},
	})
}

// rows follows the records of a tile.
func (p *home) rows(ctx context.Context, label string, of func(context.Context, dashboard.Page) []design.Row) h.Node {
	return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg(label), Rows: func(t *rx.Track) []design.Row {
		s, _ := p.data.Get(t)
		return of(ctx, s)
	}})
}
