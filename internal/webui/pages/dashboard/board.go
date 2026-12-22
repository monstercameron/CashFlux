// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"
	"fmt"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// describe returns how a tile is drawn, nil for one this page does not know.
func describe(id string) func(*home, context.Context) tile {
	return map[string]func(*home, context.Context) tile{
		dashboard.TileAccounts:  (*home).accountsTile,
		dashboard.TileBills:     (*home).billsTile,
		dashboard.TileBreakdown: (*home).breakdownTile,
		dashboard.TileBudgets:   (*home).budgetsTile,
		dashboard.TileChanges:   (*home).changesTile,
		dashboard.TileForecast:  (*home).forecastTile,
		dashboard.TileGoals:     (*home).goalsTile,
		dashboard.TileMonth:     (*home).monthTile,
		dashboard.TileRecent:    (*home).recentTile,
		dashboard.TileTasks:     (*home).tasksTile,
		dashboard.TileWorth:     (*home).worthTile,
	}[id]
}

// tiles is the board. It is laid out again when a tile comes or goes, and for another member,
// because the links of its tiles carry the member along.
func (p *home) tiles(context.Context) h.Node {
	return h.Key(p.placed, func(ctx context.Context, _ string) h.Node {
		var items []widgets.GridItem
		for _, placed := range p.board(rx.Untracked()) {
			items = append(items, widgets.GridItem{Full: placed.full, Body: func(ctx context.Context) h.Node {
				return p.tile(ctx, placed.id, describe(placed.id)(p, ctx))
			}})
		}
		return widgets.Grid(ctx, widgets.GridOpts{Common: kit.Common{AriaLabel: kit.Msg("web.dashboard.board")}, Columns: 2, Items: items})
	})
}

// placed tells one layout from another.
func (p *home) placed(t *rx.Track) string {
	s, _ := p.data.Get(t)
	return fmt.Sprint(s.member, p.board(t))
}

// place is a tile on the board, over its full width or half of it.
type place struct {
	id   string
	full bool
}

// board returns the tiles that are shown, in order. What changed is there only when something did.
func (p *home) board(t *rx.Track) []place {
	s, _ := p.data.Get(t)
	changes, _ := p.changes.Get(t)
	var out []place
	for _, tile := range s.board.Tiles {
		if s.board.Hidden.IsHidden(tile.ID) || describe(tile.ID) == nil || tile.ID == dashboard.TileChanges && len(changes.Items) == 0 {
			continue
		}
		out = append(out, place{id: tile.ID, full: tile.ColSpan == dashboard.Full})
	}
	return out
}

// figures follows the figures of one tile; the zero value until they are there.
func figures[T any](p *home, pick func(dashboard.Tiles) *T) rx.Getter[T] {
	return design.Field(p.data, func(s sheet) (out T) {
		if found := pick(s.Tiles); found != nil {
			out = *found
		}
		return out
	})
}

// leadsTo is the link of a tile to the page behind it.
func (p *home) leadsTo(label, href string) *widgets.Action {
	return &widgets.Action{ID: "page", Label: kit.Msg(label), Href: p.data.Peek().address(href, "")}
}

// emptyTile is what a tile shows instead of figures while there are none: what will be here, and
// for those who may, the button that adds the first one.
type emptyTile struct {
	when      func(sheet) bool
	text      func(sheet) kit.Text
	add, href string
}

func always(key string) func(sheet) kit.Text {
	return func(sheet) kit.Text { return kit.Msg(key) }
}

func (p *home) empty(o emptyTile) rx.Getter[*widgets.EmptyOpts] {
	return design.Field(p.data, func(s sheet) *widgets.EmptyOpts {
		if !o.when(s) {
			return nil
		}
		out := &widgets.EmptyOpts{Title: o.text(s)}
		if s.CanEdit && o.add != "" {
			out.Actions = []widgets.Action{{ID: "add", Label: kit.Msg(o.add), Href: o.href}}
		}
		return out
	})
}

// list shows records inside a tile, a drawer or the first steps.
func list(ctx context.Context, label string, rows rx.Getter[[]design.Row]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg(label), Rows: rows})
}

// line is a sentence of its own, there while it has something to say.
func line(ctx context.Context, says rx.Getter[*design.Sentence]) h.Node {
	return h.Key(func(t *rx.Track) string {
		if s := says(t); s != nil {
			return s.String(ctx)
		}
		return ""
	}, func(ctx context.Context, _ string) h.Node {
		if s := says(rx.Untracked()); s != nil {
			return h.P(s.Nodes(ctx))
		}
		return h.Fragment()
	})
}

func plural(ctx context.Context, key string, n int, args ...i18n.Arg) string {
	return i18n.Plural(ctx, key, float64(n), append(args, i18n.Int("count", n))...)
}
