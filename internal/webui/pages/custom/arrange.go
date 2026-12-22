// SPDX-License-Identifier: MIT

package custom

import (
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// openTiles is the word in ?open= for the drawer that arranges the tiles.
const openTiles = "tiles"

// drawer says which tiles stand on the page, in which order and how wide.
func (p *custom) drawer(ctx context.Context) h.Node {
	return design.Drawer(ctx, design.DrawerOpts{
		Key: func(t *rx.Track) string { return p.rc.Query(t, design.OpenKey) }, Ready: p.data.Ready, Close: func() { p.open("") },
		Title: func(string) kit.Text { return kit.Msg("web.board.arrange") },
		Body: func(ctx context.Context, key string, close func()) h.Node {
			if key != openTiles || !p.data.Peek().CanEdit {
				return design.Gone(ctx, close)
			}
			return p.arranger(ctx)
		},
	})
}

func (p *custom) open(word string) { p.rc.SetQuery(design.OpenKey, word, router.WithScroll(false)) }

func (p *custom) arranger(ctx context.Context) h.Node {
	return design.Arranger(ctx, design.ArrangerOpts{
		On:  design.Field(p.data, func(s sheet) []design.BoardChoice { return choices(s.Tiles) }),
		Off: design.Field(p.data, func(s sheet) []design.BoardChoice { return choices(s.Others) }),
		Move: func(id, neighbourID string) {
			p.change("web.board.moved", func(ctx context.Context, page string) (kernel.Receipt, error) {
				return p.area.PlaceTile(ctx, page, id, neighbourID)
			})
		},
		Resize: func(id string, size design.TileSize) {
			p.change("web.board.sized", func(ctx context.Context, page string) (kernel.Receipt, error) {
				return p.area.ResizeTile(ctx, page, id, widthOf(size))
			})
		},
		Add: func(id string) {
			p.change("web.board.added", func(ctx context.Context, page string) (kernel.Receipt, error) { return p.area.PutTile(ctx, page, id) })
		},
		Remove: func(id string) {
			p.change("web.board.removed", func(ctx context.Context, page string) (kernel.Receipt, error) { return p.area.TakeOff(ctx, page, id) })
		},
		More: p.changeTile,
	})
}

// change saves one step of arranging. Reading again shows the step on examples too, which do not
// go through the kernel, and what is saved when the step fails.
func (p *custom) change(done string, do func(ctx context.Context, pageID string) (kernel.Receipt, error)) {
	page := p.data.Peek().ID
	p.do.Queue(design.RunOpts{Done: kit.Msg(done), Do: func(ctx context.Context) (kernel.Receipt, error) {
		defer p.data.Reload()
		return do(ctx, page)
	}})
}

// changeTile leads to Studio, where a tile is made. One that stands on other boards says so,
// because it changes there as well.
func (p *custom) changeTile(id string) []widgets.Action {
	label := "web.custom.tile.change"
	for _, tile := range p.data.Peek().Tiles {
		if tile.ID == id && tile.Elsewhere {
			label = "web.custom.tile.everywhere"
		}
	}
	return []widgets.Action{{ID: "change", Label: kit.Msg(label), Href: "/studio?edit=" + url.QueryEscape(id)}}
}

var sizes = map[pages.Width]design.TileSize{pages.Small: design.TileSmall, pages.Half: design.TileHalf, pages.Full: design.TileFull}

func widthOf(size design.TileSize) pages.Width {
	for width, name := range sizes {
		if name == size {
			return width
		}
	}
	return pages.Full
}

func placed(tiles []pages.Tile) []design.Placed {
	out := make([]design.Placed, len(tiles))
	for i, tile := range tiles {
		out[i] = design.Placed{ID: tile.ID, Size: sizes[tile.Width]}
	}
	return out
}

func choices(tiles []pages.Tile) []design.BoardChoice {
	out := make([]design.BoardChoice, len(tiles))
	for i, where := range placed(tiles) {
		out[i] = design.BoardChoice{Placed: where, Title: tiles[i].Title}
		for _, width := range tiles[i].Widths {
			out[i].Sizes = append(out[i].Sizes, sizes[width])
		}
	}
	return out
}
