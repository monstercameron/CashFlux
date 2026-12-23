// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// tileList is every tile the household has made: a gallery where there is room for pictures, because a
// tile is known by how it looks, and a list on a phone.
func (p *page) tileList(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[studio.Page]{
		Data: p.tiles, Lines: 6,
		Empty:     func(made studio.Page) bool { return len(made.Tiles) == 0 },
		EmptyView: &widgets.EmptyOpts{Title: kit.Msg("web.studio.empty.tiles"), Text: kit.Msg("web.studio.empty.tiles.text"), HeadingLevel: 2, Compact: true},
		View: func(ctx context.Context, made rx.Getter[studio.Page]) h.Node {
			return h.IfElse(p.phone,
				func(ctx context.Context) h.Node { return p.tileRows(ctx, made) },
				func(ctx context.Context) h.Node { return p.gallery(ctx, made) })
		},
	})
}

func (p *page) tileRows(ctx context.Context, made rx.Getter[studio.Page]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.studio.view.tiles"), Rows: func(t *rx.Track) []design.Row {
		now := made(t)
		above := needsOf(now, tilesView)
		above = above[:min(len(above), mostNeeds)]
		rows := make([]design.Row, len(now.Tiles))
		for i, tile := range now.Tiles {
			rows[i] = p.tileRow(ctx, tile, now.CanEdit)
			switch {
			case tile.Trouble == nil:
			case slices.ContainsFunc(above, func(trouble studio.Trouble) bool { return !trouble.Figure && trouble.ID == tile.ID }):
				rows[i].Actions = []widgets.Action{leadsToNeed(ctx, tile)}
			default:
				rows[i].Note, rows[i].NoteTone = troubleShort(ctx, *tile.Trouble), design.Watch
			}
		}
		return rows
	}})
}

// leadsToNeed is the mark of a tile that does not work. What is wrong stands once, above the list.
func leadsToNeed(ctx context.Context, tile studio.TileRow) widgets.Action {
	return widgets.Action{
		ID: "need", Label: kit.Msg("web.studio.need"), Leading: design.IconWarning.Draw, Variant: kit.Ghost, Href: "/studio#" + needID(tile.ID),
		Attrs: []h.Item{h.Aria("label", i18n.T(ctx, "web.studio.need.of", i18n.Str("name", tile.Title)))},
	}
}

func (p *page) tileRow(ctx context.Context, tile studio.TileRow, canEdit bool) design.Row {
	row := design.Row{
		ID: tile.ID, Title: tile.Title, Href: changeTile(tile.ID).href(),
		Facts: []design.Fact{{Text: i18n.T(ctx, "web.studio.kind."+string(tile.Kind))}, {Text: placesText(ctx, tile.Places)}},
	}
	if tile.Value != nil {
		row.Reading = sumText(ctx, *tile.Value, tile.Missing)
	}
	if canEdit {
		row.Menu = []widgets.MenuEntry{
			{ID: "copy", Label: kit.Msg("web.studio.copy"), OnSelect: func() { p.goTo(newTile(tile.ID)) }},
			{ID: "delete", Label: kit.Msg("web.studio.delete"), OnSelect: func() { p.removeTile(tile.ID) }},
		}
	}
	return row
}

func (p *page) removeTile(id string) {
	p.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.Made.RemoveTile(ctx, id) },
		Done: kit.Msg("web.studio.deleted"),
	})
}

// placesText says on which boards a tile stands: "On Home and Side hustle".
func placesText(ctx context.Context, places []studio.Place) string {
	if len(places) == 0 {
		return i18n.T(ctx, "web.studio.onNone")
	}
	first := i18n.Str("place", placeName(ctx, places[0]))
	switch len(places) {
	case 1:
		return i18n.T(ctx, "web.studio.onOne", first)
	case 2:
		return i18n.T(ctx, "web.studio.onTwo", first, i18n.Str("other", placeName(ctx, places[1])))
	}
	return i18n.T(ctx, "web.studio.onMany", first, i18n.Int("count", len(places)-1))
}

func placeName(ctx context.Context, place studio.Place) string {
	if place.ID == studio.HomeID {
		return i18n.T(ctx, "web.studio.home")
	}
	return place.Name
}

// troubleShort is what does not work, below the name it is about.
func troubleShort(ctx context.Context, trouble studio.Trouble) string {
	switch trouble.Kind {
	case studio.GoneFigure:
		return i18n.T(ctx, "web.studio.wrong.gone")
	case studio.GoneRecord:
		return i18n.T(ctx, "web.studio.wrong.record")
	case studio.NoRate:
		return withoutText(ctx, trouble.Currencies)
	}
	return problemText(ctx, trouble.Problem)
}

// kinds are what a tile can start as. Steps are made from a tile that is there.
var kinds = []studio.Kind{studio.Figure, studio.Records, studio.Chart, studio.Note, studio.Picture, studio.Table}

// starts is what a new tile can begin with: something ready, or a kind.
func (p *page) starts(ctx context.Context, asked address) h.Node {
	ready := design.Read(ctx, p.Made.Ready)
	leads := func(from string) string { return address{edit: design.OpenNew, from: from, place: asked.place}.href() }
	return design.Record(ctx, design.RecordOpts{
		Close: p.close,
		Sections: []design.Section{
			{Title: kit.Msg("web.studio.new.ready"), Body: func(ctx context.Context) h.Node {
				return design.Load(ctx, design.LoadOpts[[]studio.Ready]{Data: ready, Lines: 8, View: func(ctx context.Context, all rx.Getter[[]studio.Ready]) h.Node {
					return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.studio.new.ready"), Plain: true, Rows: func(t *rx.Track) []design.Row {
						var rows []design.Row
						for _, tile := range all(t) {
							row := design.Row{ID: tile.ID, Title: readyTitle(ctx, tile.ID), Href: leads(tile.ID)}
							if tile.Value != nil {
								row.Reading = sumText(ctx, *tile.Value, tile.Missing)
							}
							rows = append(rows, row)
						}
						return rows
					}})
				}})
			}},
			{Title: kit.Msg("web.studio.new.start"), Body: func(ctx context.Context) h.Node {
				var rows []design.Row
				for _, kind := range kinds {
					rows = append(rows, design.Row{
						ID: string(kind), Title: i18n.T(ctx, "web.studio.kind."+string(kind)), Href: leads(string(kind)),
						Detail: i18n.T(ctx, "web.studio.kind."+string(kind)+".text"),
					})
				}
				return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.studio.new.start"), Plain: true, Rows: rx.Const(rows)})
			}},
			{Title: kit.Msg("web.studio.new.home"), Body: func(ctx context.Context) h.Node {
				return h.P(kit.Link(ctx, kit.LinkOpts{Label: kit.Msg("web.studio.new.toHome"), Href: "/?open=tiles"}))
			}},
		},
	})
}

func readyTitle(ctx context.Context, id string) string { return i18n.T(ctx, "web.studio.ready."+id) }
