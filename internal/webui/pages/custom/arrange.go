// SPDX-License-Identifier: MIT

package custom

import (
	"context"
	"net/url"
	"slices"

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

// drawer holds what can be changed about the page: its tiles, or its name and its sentence. It stays
// closed for somebody who may only look, also when they come with the address of a form.
func (p *custom) drawer(ctx context.Context) h.Node {
	return design.Drawer(ctx, design.DrawerOpts{
		Key: p.opened,
		Ready: func(t *rx.Track) bool {
			if !p.data.Ready(t) {
				return false
			}
			if p.opened(t) != openSettings {
				return true
			}
			list, ok := p.list.Get(t)
			return ok && list.loaded
		}, Close: func() { design.CloseDrawer(p.rc) },
		Title: func(key string) kit.Text {
			if key == openSettings {
				return kit.Msg("web.custom.settings")
			}
			return kit.Msg("web.board.arrange")
		},
		Body: func(ctx context.Context, key string, close func()) h.Node {
			if key == openSettings {
				return p.settings(ctx, close)
			}
			return p.arranger(ctx)
		},
	})
}

// opened is the word of the drawer that is open, or empty.
func (p *custom) opened(t *rx.Track) string {
	word := p.rc.Query(t, design.OpenKey)
	if s, ok := p.data.Get(t); !ok || !s.CanEdit || word != openTiles && word != openSettings {
		return ""
	}
	return word
}

func (p *custom) open(word string) { p.rc.SetQuery(design.OpenKey, word, router.WithScroll(false)) }

func (p *custom) arranger(ctx context.Context) h.Node {
	return design.Arranger(ctx, design.ArrangerOpts{
		On:  design.Field(p.data, func(s sheet) []design.BoardChoice { return choices(s.Tiles) }),
		Off: design.Field(p.data, func(s sheet) []design.BoardChoice { return choices(s.Others) }),
		Move: func(id, neighbourID string) {
			p.step("web.board.moved", func(ctx context.Context, page string) (kernel.Receipt, error) {
				return p.area.PlaceTile(ctx, page, id, neighbourID)
			})
		},
		Resize: func(id string, size design.TileSize) {
			p.step("web.board.sized", func(ctx context.Context, page string) (kernel.Receipt, error) {
				return p.area.ResizeTile(ctx, page, id, widthOf(size))
			})
		},
		Add: func(id string) {
			p.step("web.board.added", func(ctx context.Context, page string) (kernel.Receipt, error) { return p.area.PutTile(ctx, page, id) })
		},
		Remove: func(id string) {
			p.step("web.board.removed", func(ctx context.Context, page string) (kernel.Receipt, error) { return p.area.TakeOff(ctx, page, id) })
		},
		BuildHref: buildTileHref(p.data.Peek().ID),
		More:      p.changeTile,
	})
}

func buildTileHref(pageID string) string {
	if pageID == "" {
		return ""
	}
	return "/studio?open=new&on=" + url.QueryEscape(pageID)
}

// step saves one step of arranging. Reading again shows the step on examples too, which do not
// go through the kernel, and what is saved when the step fails.
func (p *custom) step(done string, do func(ctx context.Context, pageID string) (kernel.Receipt, error)) {
	page := p.data.Peek().ID
	p.do.Queue(design.RunOpts{Done: kit.Msg(done), Do: func(ctx context.Context) (kernel.Receipt, error) {
		defer p.data.Reload()
		return do(ctx, page)
	}})
}

// changeTile leads to Studio, where a tile is made. A damaged tile has no editable Studio record,
// so only "Take off" stays offered. One that stands on other boards says so, because it changes
// there as well.
func (p *custom) changeTile(id string) []widgets.Action {
	label := "web.custom.tile.change"
	for _, tile := range p.data.Peek().Tiles {
		if tile.ID != id {
			continue
		}
		if tile.Damaged {
			return nil
		}
		if tile.Elsewhere {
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

// roomOf is about how many lines a tile takes. Only one that shows nothing but figures can be small.
func roomOf(tile pages.Tile) int {
	if slices.Contains(tile.Widths, pages.Small) {
		return 2
	}
	return 15
}

func placed(tiles []pages.Tile) []design.Placed {
	out := make([]design.Placed, len(tiles))
	for i, tile := range tiles {
		out[i] = design.Placed{ID: tile.ID, Size: sizes[tile.Width], Lines: roomOf(tile)}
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
