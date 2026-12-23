// SPDX-License-Identifier: MIT

package studio

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// gallery shows each tile as it looks on a board, only shorter.
func (p *page) gallery(ctx context.Context, made rx.Getter[studio.Page]) h.Node {
	return design.Board(ctx, design.BoardOpts{
		Label: kit.Msg("web.studio.view.tiles"),
		Tiles: func(t *rx.Track) []design.Placed {
			tiles := made(t).Tiles
			out := make([]design.Placed, len(tiles))
			for i, tile := range tiles {
				out[i] = design.Placed{ID: tile.ID, Size: sampleSize(tile.Shown)}
			}
			return out
		},
		Tile: func(ctx context.Context, id string) design.Tile { return p.sample(ctx, made, id) },
	})
}

// sampleSize gives one figure a small tile and everything else half a board, whatever the tile takes
// where it stands.
func sampleSize(shown studio.Shown) design.TileSize {
	if shown.Kind == studio.Figure && len(shown.Lines) == 1 && shown.Lines[0].Target == nil && shown.Lines[0].Before == nil {
		return design.TileSmall
	}
	return design.TileHalf
}

// sample is one tile of the gallery, with its places below it and the way to its form.
func (p *page) sample(ctx context.Context, made rx.Getter[studio.Page], id string) design.Tile {
	tile := func(t *rx.Track) studio.TileRow {
		for _, one := range made(t).Tiles {
			if one.ID == id {
				return one
			}
		}
		return studio.TileRow{}
	}
	act := func(t *rx.Track) string {
		if made(t).CanEdit {
			return i18n.T(ctx, "web.studio.change")
		}
		return i18n.T(ctx, "web.studio.open")
	}
	return design.Tile{
		Title: kit.Fn(func(t *rx.Track) string { return tile(t).Title }),
		Link: &widgets.Action{ID: "open", Label: kit.Fn(act), Href: changeTile(id).href(), Attrs: []h.Item{h.BindAttr("aria-label", func(t *rx.Track) string {
			return i18n.T(ctx, "web.studio.for", i18n.Str("act", act(t)), i18n.Str("name", tile(t).Title))
		})}},
		Says: func(t *rx.Track) *design.Sentence {
			shown := tile(t).Shown
			if emptyText(ctx, shown, false) != nil {
				return nil
			}
			return says(ctx, shown)
		},
		Body: func(ctx context.Context) h.Node {
			return h.Key(func(t *rx.Track) string {
				now := tile(t)
				return shape(now.Shown) + placesText(ctx, now.Places)
			}, func(ctx context.Context, _ string) h.Node {
				return p.sampleBody(ctx, tile(rx.Untracked()), made(rx.Untracked()).CanEdit)
			})
		},
	}
}

func (p *page) sampleBody(ctx context.Context, tile studio.TileRow, canEdit bool) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			// What fails says why in its own place.
			if nothing := emptyText(ctx, tile.Shown, false); nothing != nil {
				return h.P(nothing.Title.Node(ctx))
			}
			return source{picture: p.Picture, short: true}.evidence(ctx, brief(tile.Shown))
		},
		func(ctx context.Context) h.Node {
			items := []func(context.Context) h.Node{func(ctx context.Context) h.Node {
				return h.P(ds.Muted, h.T(placesText(ctx, tile.Places)))
			}}
			if canEdit {
				items = append(items, func(ctx context.Context) h.Node {
					return kit.Button(ctx, kit.ButtonOpts{
						Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Msg("web.studio.copyFor", i18n.Str("name", tile.Title))},
						Label:  kit.Msg("web.studio.copy"), Href: newTile(tile.ID).href(), Variant: kit.Ghost,
					})
				})
			}
			return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Between: true, Gap: widgets.GapSM, Items: items})
		},
	}})
}

// mostSample is how many rows, paragraphs or parts of a tile the gallery shows.
const mostSample = 3

// brief is what a tile shows without what does not fit in a small picture of it. What is left out is
// counted.
func brief(shown studio.Shown) studio.Shown {
	if left := len(shown.Rows) - mostSample; left > 0 {
		shown.Rows, shown.More = shown.Rows[:mostSample], shown.More+left
	}
	shown.File.Cells = shown.File.Cells[:min(len(shown.File.Cells), mostSample)]
	shown.Text = shown.Text[:min(len(shown.Text), mostSample)]
	parts := make([]studio.Shown, min(len(shown.Parts), mostSample))
	for i := range parts {
		parts[i] = brief(shown.Parts[i])
	}
	shown.Parts = parts
	return shown
}
