// SPDX-License-Identifier: MIT

// Package custom shows the pages that people build in Studio. page.go holds the page, answer.go the
// sentence at its top, left.go parts from earlier versions that no tile can show, arrange.go which
// tiles stand on it, settings.go the form of its name and sentence, and copy.go the wording. Tiles
// are drawn by Studio.
package custom

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"sync/atomic"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/head"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Commands are what the page takes from other pages.
type Commands struct {
	// CustomTile draws a tile that was made in Studio.
	CustomTile func(ctx context.Context, id string) design.Tile
	// CustomTiles draws all placed tiles using one shared batched read when provided.
	CustomTiles func(ctx context.Context, ids rx.Getter[[]string]) func(ctx context.Context, id string) design.Tile
}

// Page shows the examples, which bring drawings of their own tiles. For real records it returns nil:
// their page is New, which takes the drawings from Studio.
func Page(area pages.API) router.PageFunc {
	if made, ok := area.(*example); ok {
		return New(area, Commands{CustomTile: made.draw})
	}
	return nil
}

// custom is the page while it is open.
type custom struct {
	area   pages.API
	others Commands
	rc     *router.Context
	data   *design.Data[sheet]
	// list has every page as its settings form fills it in. It is read only when that form opens.
	list *design.Data[pageList]
	do   *design.Command
	// shown is the id of the page that was last read here.
	shown atomic.Pointer[string]
}

// pageList keeps whether the list was read for the open settings form, so an empty default never
// flashes "gone" while the real list loads.
type pageList struct {
	pages.List
	loaded bool
}

// sheet is what was found at an address.
type sheet struct {
	pages.Page
	// missing is true when no page has or had the address.
	missing bool
}

// New returns the page on the pages area.
func New(area pages.API, others Commands) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		// One page never shows the tiles of another while its own are read.
		// Alternate an h.IfElse branch instead of h.Key so GoWebFrameWerks v1.23.1 does not
		// fall back and double-render the h.IfElse body (see internal/webui/mount.go).
		var (
			hasInit bool
			curSlug string
			parity  bool
		)
		when := func(t *rx.Track) bool {
			next := rc.PathValue(t, "slug")
			if !hasInit {
				hasInit, curSlug = true, next
				return parity
			}
			// Without one the browser is on its way to another page. This one stays as it is until then, because
			// the way back leads to the place where it was left.
			if next != "" && next != curSlug {
				curSlug = next
				parity = !parity
			}
			return parity
		}
		branch := func(ctx context.Context) h.Node {
			slug := curSlug
			p := &custom{area: area, others: others, rc: rc, do: design.NewCommand(ctx)}
			p.data = design.ReadBy(ctx, rx.Const(slug), p.read)
			p.list = design.ReadBy(ctx, func(t *rx.Track) bool { return p.opened(t) == openSettings }, func(ctx context.Context, open bool) (pageList, error) {
				if !open {
					return pageList{}, nil
				}
				list, err := area.List(ctx)
				return pageList{List: list, loaded: err == nil}, err
			})
			p.forward(ctx, slug)
			return h.IfElse(design.Field(p.data, func(s sheet) bool { return s.missing }), nowhere, p.page)
		}
		return h.IfElse(when, branch, branch)
	}
}

func (p *custom) read(ctx context.Context, slug string) (sheet, error) {
	page, err := p.area.Page(ctx, slug)
	if id := p.shown.Load(); id != nil && errors.Is(err, kernel.ErrNotFound) {
		page, err = p.moved(ctx, *id)
	}
	if errors.Is(err, kernel.ErrNotFound) {
		return sheet{missing: true}, nil
	}
	if err == nil {
		p.shown.Store(&page.ID)
	}
	return sheet{Page: page}, err
}

// moved finds a page whose address is gone while it was shown. That happens when a new name is undone:
// the address that came with it is not kept as a former one.
func (p *custom) moved(ctx context.Context, id string) (pages.Page, error) {
	list, err := p.area.List(ctx)
	if err != nil {
		return pages.Page{}, err
	}
	i := slices.IndexFunc(list.Pages, func(row pages.Row) bool { return row.ID == id })
	if i < 0 {
		return pages.Page{}, kernel.ErrNotFound
	}
	return p.area.Page(ctx, list.Pages[i].Slug)
}

// forward replaces an address that is no longer the page's with the present one.
func (p *custom) forward(ctx context.Context, slug string) {
	rx.WatchSync(ctx, func(t *rx.Track) {
		now := design.Field(p.data, func(s sheet) string { return s.Slug })(t)
		if now == "" || now == slug {
			return
		}
		at := p.rc.Location(rx.Untracked())
		at.Path = "/p/" + now
		rx.AfterCommit(ctx, func() { p.rc.Navigate((&url.URL{Path: at.Path, RawQuery: at.RawQuery}).String(), router.WithReplace()) })
	})
}

// nowhere stands at an address without a page.
func nowhere(ctx context.Context) h.Node {
	return h.Div(head.Title(i18n.T(ctx, "web.custom.none.title")), design.EmptyState(ctx, widgets.EmptyOpts{
		Title: kit.Msg("web.custom.none.title"), Text: kit.Msg("web.custom.none.text"), HeadingLevel: 1,
		Actions: []widgets.Action{
			{ID: "home", Label: kit.Msg("web.custom.none.home"), Href: "/"},
			{ID: "pages", Label: kit.Msg("web.custom.none.pages"), Href: "/studio?view=pages", Variant: kit.Secondary},
		},
	}))
}

func (p *custom) page(ctx context.Context) h.Node {
	return h.Fragment(design.Page(ctx, design.PageOpts{
		Title:    kit.Fn(design.Field(p.data, func(s sheet) string { return s.Name })),
		Main:     &widgets.Action{ID: "arrange", Label: kit.Msg("web.custom.arrange"), Variant: kit.Outline, OnClick: func() { p.open(openTiles) }},
		MainWhen: func(t *rx.Track) bool { s, ok := p.data.Get(t); return ok && s.CanEdit && len(s.Tiles) > 0 },
		MoreFn:   design.Field(p.data, p.more),
		ViewOnly: func(t *rx.Track) bool { s, ok := p.data.Get(t); return ok && !s.CanEdit },
		Opening:  design.Field(p.data, func(s sheet) *design.Opening { return p.opening(ctx, s.Page) }),
		Body:     p.body,
	}), p.drawer(ctx))
}

func (p *custom) more(s sheet) []widgets.MenuEntry {
	if !s.CanEdit {
		return nil
	}
	return []widgets.MenuEntry{
		{ID: "arrange", Label: kit.Msg("web.custom.arrange"), OnSelect: func() { p.open(openTiles) }},
		{ID: "settings", Label: kit.Msg("web.custom.settings"), OnSelect: func() { p.open(openSettings) }},
	}
}

func (p *custom) body(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[sheet]{Data: p.data, Lines: 8, View: func(ctx context.Context, page rx.Getter[sheet]) h.Node {
		drawTile := p.others.CustomTile
		if p.others.CustomTiles != nil {
			ids := func(t *rx.Track) []string {
				tiles := page(t).Tiles
				out := make([]string, len(tiles))
				for i, tile := range tiles {
					out[i] = tile.ID
				}
				return out
			}
			drawTile = p.others.CustomTiles(ctx, ids)
		}
		return h.Fragment(p.left(ctx, page), design.Board(ctx, design.BoardOpts{
			Label: kit.Fn(func(t *rx.Track) string {
				return i18n.T(ctx, "web.custom.board", i18n.Str("page", page(t).Name))
			}),
			Tiles: func(t *rx.Track) []design.Placed { return placed(page(t).Tiles) },
			Tile:  named(page, drawTile),
			OnAdd: p.adding(),
		}))
	}})
}

// named calls a tile by the name the page already knows while what it shows is still being read, so that
// none is called untitled for a moment.
func named(page rx.Getter[sheet], draw func(context.Context, string) design.Tile) func(context.Context, string) design.Tile {
	return func(ctx context.Context, id string) design.Tile {
		tile := draw(ctx, id)
		if tile.Waiting == nil {
			return tile
		}
		waiting, drawn := tile.Waiting, tile.Title.Getter(ctx)
		tile.Title = kit.Fn(func(t *rx.Track) string {
			if waiting(t) {
				tiles := page(t).Tiles
				if i := slices.IndexFunc(tiles, func(one pages.Tile) bool { return one.ID == id }); i >= 0 {
					return tiles[i].Title
				}
			}
			return drawn(t)
		})
		return tile
	}
}

// adding opens the drawer from an empty board, for those who may.
func (p *custom) adding() func() {
	if !p.data.Peek().CanEdit {
		return nil
	}
	return func() { p.open(openTiles) }
}
