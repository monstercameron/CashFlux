// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

var sizes = map[int]design.TileSize{dashboard.Small: design.TileSmall, dashboard.Half: design.TileHalf, dashboard.Full: design.TileFull}

// describe returns how a standard tile is drawn, nil for any other.
func describe(id string) func(*home, context.Context) design.Tile {
	return map[string]func(*home, context.Context) design.Tile{
		dashboard.TileAccounts:  (*home).accountsTile,
		dashboard.TileBills:     (*home).billsTile,
		dashboard.TileBreakdown: (*home).breakdownTile,
		dashboard.TileBudgets:   (*home).budgetsTile,
		dashboard.TileCashFlow:  (*home).cashFlowTile,
		dashboard.TileChanges:   (*home).changesTile,
		dashboard.TileForecast:  (*home).forecastTile,
		dashboard.TileGoals:     (*home).goalsTile,
		dashboard.TileMonth:     (*home).monthTile,
		dashboard.TileRecent:    (*home).recentTile,
		dashboard.TileTasks:     (*home).tasksTile,
		dashboard.TileWorth:     (*home).worthTile,
	}[id]
}

// tileBodyLines reserves approximate line-heights while a Near tile waits to enter the viewport so
// nothing jumps and Back scroll restoration has the expected page height.
var tileBodyLines = map[string]int{
	dashboard.TileBudgets:   19,
	dashboard.TileMonth:     10,
	dashboard.TileRecent:    13,
	dashboard.TileTasks:     17,
	dashboard.TileWorth:     17,
	dashboard.TileAccounts:  13,
	dashboard.TileBills:     13,
	dashboard.TileBreakdown: 11,
	dashboard.TileCashFlow:  13,
	dashboard.TileChanges:   9,
	dashboard.TileForecast:  10,
	dashboard.TileGoals:     14,
}

func bodyLines(id string) int {
	if n, ok := tileBodyLines[id]; ok {
		return n
	}
	return 13
}

// boardLines is about how high the board is on a phone, where its tiles stand one below the other.
func boardLines(tiles []design.Placed) int {
	lines := 0
	for _, tile := range tiles {
		lines += tile.Lines + 4 // the title of a tile, its edges and the gap below it
	}
	return lines
}

// tiles is the board. It is drawn again for another member and in another month, because the links of its
// tiles carry both along. Near defers off-screen tile bodies until they approach the viewport while
// keeping tile headings mounted and expanding on print, find-in-page, or fragment links.
func (p *home) tiles(context.Context) h.Node {
	return h.Key(design.Field(p.data, func(s sheet) string { return s.member + " " + s.Today.Format(isoMonth) }), func(ctx context.Context, _ string) h.Node {
		return design.Board(ctx, design.BoardOpts{
			Label: kit.Msg("web.dashboard.board"), Near: true, Tiles: p.placed, OnAdd: func() { p.open(openTiles) },
			Tile: func(ctx context.Context, id string) design.Tile {
				tile := p.drawn(p.data.Peek(), id)(ctx)
				if tile.Failed == nil {
					tile.Failed = design.Field(p.data, func(s sheet) error { return s.Tiles.Failed[id] })
					tile.Retry = p.data.Reload
				}
				return tile
			},
		})
	})
}

// placed returns the tiles that are on the board, in order. What changed is there only when
// something did.
func (p *home) placed(t *rx.Track) []design.Placed {
	s, _ := p.data.Get(t)
	changes, _ := p.changes.Get(t)
	var out []design.Placed
	for _, tile := range s.board.Tiles {
		if s.board.Hidden.IsHidden(tile.ID) || p.drawn(s, tile.ID) == nil || tile.ID == dashboard.TileChanges && len(changes.Items) == 0 {
			continue
		}
		out = append(out, design.Placed{ID: tile.ID, Size: s.size(tile.ID, tile.ColSpan), Lines: bodyLines(tile.ID)})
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
func (p *home) leadsTo(ctx context.Context, label, href string) *widgets.Action {
	s := p.data.Peek()
	return &widgets.Action{ID: "page", Label: kit.Fn(func(t *rx.Track) string { s, _ := p.data.Get(t); return i18n.T(ctx, s.linkKey(label, href)) }), Href: s.address(href, "")}
}

// leadsToAll is the link of a tile with a list. It says how many there are when the tile leaves some out.
func (p *home) leadsToAll(ctx context.Context, label, href string, count func(dashboard.Tiles) (all, shown int)) *widgets.Action {
	to := p.leadsTo(ctx, label, href)
	to.Label = kit.Fn(design.Field(p.data, func(s sheet) string {
		if all, shown := count(s.Tiles); all > shown && s.linkKey(label, href) == label {
			return i18n.T(ctx, label+".count", design.Count("count", all))
		}
		return i18n.T(ctx, s.linkKey(label, href))
	}))
	return to
}

// emptyTile is what a tile shows instead of figures while there are none: what will be here, and
// for those who may, the button that adds the first one. The first steps have such buttons too, so
// tiles leave theirs out while those are on the page.
type emptyTile struct {
	when      func(sheet) bool
	text      func(sheet) kit.Text
	add, href string
	// other gives the button another word and address, nil when it always has the same.
	other func(sheet) (add, href string)
	// noRate is true when an exchange rate is what is missing, so that the button adds one instead.
	noRate func(sheet) bool
}

// addRate opens the exchange rates.
const addRate = "/settings?view=currencies"

// addAccount opens the form for an account.
const addAccount = "/accounts?open=new"

func always(key string) func(sheet) kit.Text {
	return func(sheet) kit.Text { return kit.Msg(key) }
}

func (p *home) empty(o emptyTile) rx.Getter[*widgets.EmptyOpts] {
	return design.Field(p.data, func(s sheet) *widgets.EmptyOpts {
		if !o.when(s) {
			return nil
		}
		out := &widgets.EmptyOpts{Title: o.text(s)}
		if o.href == addAccount && s.Setup.AllArchived {
			// There are accounts, and the answer at the top has the ways to use one.
			return &widgets.EmptyOpts{Title: kit.Msg("web.dashboard.answer.archived")}
		}
		if s.CanEdit && !s.starting() && o.add != "" {
			add, href := o.add, o.href
			if o.other != nil {
				add, href = o.other(s)
			}
			out.Actions = []widgets.Action{{ID: "add", Label: kit.Msg(add), Href: href}}
			if o.noRate != nil && o.noRate(s) {
				out.Actions = []widgets.Action{{ID: "rate", Label: kit.Msg("web.dashboard.act.rate"), Href: addRate}}
			}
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
	return i18n.Plural(ctx, key, float64(n), append(args, design.Count("count", n))...)
}
