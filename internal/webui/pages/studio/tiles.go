// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/storage"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The ways to look at the household's tiles. The device remembers the last one.
const (
	asWall = "wall"
	asList = "list"
)

// manyTiles is from how many on people look for a tile instead of just seeing it.
const manyTiles = 12

// tileResult distinguishes a real Tiles response from the skipped wall-open placeholder so
// switching Wall -> List never sees a fake Total == 0 and unmounts tileTools.
type tileResult struct {
	list   studio.TileList
	loaded bool
}

// tileList is every tile the household has made: as a wall of the tiles themselves or as a list, with
// a search when there are many.
func (p *page) tileList(ctx context.Context) h.Node {
	remembered := storage.LocalSignal(ctx, "cashflux.studio.tiles", asWall)
	way := rx.New(remembered.Peek())
	asked := func(t *rx.Track) studio.TilesQuery {
		now := p.at(t)
		return studio.TilesQuery{Search: now.search, Kind: studio.Kind(now.kind), Values: way.Get(t) == asList}
	}
	rx.WatchSync(ctx, func(t *rx.Track) {
		if now := p.at(t); !now.making() {
			p.looked.Set(address{view: tilesView, search: now.search, kind: now.kind})
		}
	})
	useOpened := func(t *rx.Track) bool {
		q := asked(t)
		return (p.started != nil || p.opened != nil) && !q.Values && q.Search == "" && q.Kind == ""
	}
	found := design.ReadBy(ctx, asked, func(ctx context.Context, q studio.TilesQuery) (tileResult, error) {
		if (p.started != nil || p.opened != nil) && !q.Values && q.Search == "" && q.Kind == "" {
			// Default wall open reads Tiles and Shown from p.started/p.opened instead of issuing extra queries.
			return tileResult{}, nil
		}
		if q.Values {
			p.requestFull()
		}
		list, err := p.Made.Tiles(ctx, q)
		return tileResult{list: list, loaded: err == nil}, err
	})
	var lastTotal int
	wallTiles := func(t *rx.Track) (studio.TileList, bool) {
		if p.started != nil {
			st, ok := p.started.Get(t)
			return st.Tiles, ok
		}
		if p.opened != nil {
			all, ok := p.opened.Get(t)
			return all.open.Tiles, ok && all.loaded
		}
		return studio.TileList{}, false
	}
	readList := func(t *rx.Track) (studio.TileList, bool) {
		if useOpened(t) {
			return wallTiles(t)
		}
		if res, ok := found.Get(t); ok && res.loaded {
			return res.list, true
		}
		return wallTiles(t)
	}
	toolsData := func(t *rx.Track) studio.TileList { all, _ := readList(t); return all }
	hasTiles := func(t *rx.Track) bool {
		if !p.tiles.Ready(t) {
			return false
		}
		if all, ok := readList(t); ok {
			lastTotal = all.Total
			return all.Total > 0
		}
		return lastTotal > 0
	}
	// Keep tileTools outside the useOpened branch so switching Wall <-> List never drops focus.
	return stacked(ctx,
		func(ctx context.Context) h.Node {
			return h.If(hasTiles, func(ctx context.Context) h.Node {
				return p.tileTools(ctx, toolsData, way, remembered.Set)
			})
		},
		func(ctx context.Context) h.Node { return p.tileListBody(ctx, way, useOpened, found) },
	)
}

func (p *page) tileListBody(ctx context.Context, way *rx.Signal[string], useOpened rx.Getter[bool], found *design.Data[tileResult]) h.Node {
	bodyOf := func(ctx context.Context, all rx.Getter[studio.TileList]) h.Node {
		none := func(t *rx.Track) bool { return all(t).Count == 0 }
		return h.IfElse(none, func(ctx context.Context) h.Node { return h.P(ds.Muted, kit.Msg("web.studio.tiles.none").Node(ctx)) },
			func(ctx context.Context) h.Node {
				return h.IfElse(func(t *rx.Track) bool { return way.Get(t) == asList },
					func(ctx context.Context) h.Node { return p.tileRows(ctx, all) },
					func(ctx context.Context) h.Node { return p.wall(ctx, all) })
			})
	}
	emptyView := &widgets.EmptyOpts{Title: kit.Msg("web.studio.empty.tiles"), Text: kit.Msg("web.studio.empty.tiles.text"), HeadingLevel: 2, Compact: true}
	loadFound := func(ctx context.Context) h.Node {
		return design.Load(ctx, design.LoadOpts[tileResult]{
			Data: found, Lines: 6,
			Empty: func(res tileResult) bool { return res.loaded && res.list.Total == 0 }, EmptyView: emptyView,
			View: func(ctx context.Context, res rx.Getter[tileResult]) h.Node {
				return h.IfElse(func(t *rx.Track) bool { return p.tiles.Ready(t) && res(t).loaded },
					func(ctx context.Context) h.Node {
						return bodyOf(ctx, func(t *rx.Track) studio.TileList { return res(t).list })
					},
					func(ctx context.Context) h.Node {
						return widgets.Skeleton(ctx, widgets.SkeletonOpts{Lines: 6})
					})
			},
		})
	}
	if p.started == nil && p.opened == nil {
		return loadFound(ctx)
	}
	wallReady := func(t *rx.Track) bool {
		if p.started != nil {
			return p.started.Ready(t)
		}
		return p.opened.Ready(t)
	}
	return h.IfElse(useOpened, func(ctx context.Context) h.Node {
		tilesFromOpen := func(t *rx.Track) studio.TileList {
			if p.started != nil {
				st, _ := p.started.Get(t)
				return st.Tiles
			}
			all, _ := p.opened.Get(t)
			return all.open.Tiles
		}
		return h.IfElse(wallReady, func(ctx context.Context) h.Node {
			return h.IfElse(func(t *rx.Track) bool { return tilesFromOpen(t).Total == 0 },
				func(ctx context.Context) h.Node { return design.EmptyState(ctx, *emptyView) },
				func(ctx context.Context) h.Node { return bodyOf(ctx, tilesFromOpen) })
		}, func(ctx context.Context) h.Node {
			return widgets.Skeleton(ctx, widgets.SkeletonOpts{Lines: 6})
		})
	}, loadFound)
}

// tileTools finds one of many tiles, and changes between the two ways to look at them.
func (p *page) tileTools(ctx context.Context, all rx.Getter[studio.TileList], way *rx.Signal[string], remember func(string)) h.Node {
	many := func(t *rx.Track) bool { return all(t).Total >= manyTiles }
	locale := design.Tongue(ctx)
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Between: true, Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(context.Context) h.Node {
			return h.If(many, func(ctx context.Context) h.Node {
				return design.Filters(ctx, p.rc, design.FiltersOpts{
					Search: kit.Msg("web.studio.tiles.search"), KeepSearch: true,
					Matches: func(t *rx.Track) string {
						locale(t)
						n := all(t).Count
						return i18n.T(ctx, "web.time.show") + " " + i18n.Plural(ctx, "web.studio.page.tiles", float64(n), design.Count("count", n))
					},
					Filters: []design.Filter{{
						ID: kindKey, Label: kit.Msg("web.studio.tiles.kind"), Options: func(t *rx.Track) []kit.Option {
							return append([]kit.Option{{Label: kit.Msg("web.studio.tiles.kind.any")}}, options("web.studio.kind.", all(t).Kinds...)...)
						},
					}},
				})
			})
		},
		func(ctx context.Context) h.Node {
			return design.Segmented(ctx, kit.SegmentedOpts{
				Common: kit.Common{ID: "look"}, Label: kit.Msg("web.studio.tiles.look"), Value: way, OnChange: remember,
				Options: options("web.studio.tiles.", asWall, asList),
			})
		},
	}})
}

// tileRows are the names of the tiles with what they show, under the same heads as on the wall.
func (p *page) tileRows(ctx context.Context, all rx.Getter[studio.TileList]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.studio.view.tiles"), Groups: func(t *rx.Track) []design.Group {
		now := all(t)
		made, _ := p.tiles.Get(t)
		above := needsOf(made, tilesView)
		above = above[:min(len(above), mostNeeds)]
		groups := make([]design.Group, len(now.Boards))
		for i, board := range now.Boards {
			groups[i] = design.Group{ID: "on-" + board.Place.ID, Title: boardTitle(ctx, board.Place), Count: len(board.Tiles)}
			for _, tile := range board.Tiles {
				row := p.tileRow(ctx, tile, now.CanEdit)
				switch {
				case tile.Trouble == nil && len(tile.Doubts) > 0:
					row.Note, row.NoteTone = i18n.T(ctx, "web.studio.doubt.short"), design.Watch
				case tile.Trouble == nil:
				case slices.ContainsFunc(above, func(trouble studio.Trouble) bool { return !trouble.Figure && trouble.ID == tile.ID }):
					row.Actions = []widgets.Action{leadsToNeed(ctx, tile)}
				default:
					row.Note, row.NoteTone = troubleShort(ctx, *tile.Trouble), design.Watch
				}
				groups[i].Rows = append(groups[i].Rows, row)
			}
		}
		return groups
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
	row := design.Row{ID: tile.ID, Title: tile.Title}
	if !isDamaged(tile.Trouble) {
		row.Href = changeTile(tile.ID).href()
		row.Facts = []design.Fact{{Text: i18n.T(ctx, "web.studio.kind."+string(tile.Kind))}}
	}
	if also := alsoText(ctx, tile.Places); also != "" {
		row.Facts = append(row.Facts, design.Fact{Text: also})
	}
	if tile.Value != nil {
		row.Reading = sumText(ctx, *tile.Value, tile.Missing)
	}
	if canEdit {
		row.Menu = p.tileMenu(tile)
	}
	return row
}

// tileMenu is what can be done with a tile without opening it.
func (p *page) tileMenu(tile studio.TileRow) []widgets.MenuEntry {
	remove := widgets.MenuEntry{ID: "delete", Label: kit.Msg("web.studio.delete"), OnSelect: func() { p.removeTile(tile.ID) }}
	if isDamaged(tile.Trouble) {
		return []widgets.MenuEntry{remove}
	}
	return []widgets.MenuEntry{{ID: "copy", Label: kit.Msg("web.studio.copy"), OnSelect: func() { p.goTo(newTile(tile.ID)) }}, remove}
}

func (p *page) removeTile(id string) {
	p.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.Made.RemoveTile(ctx, id) },
		Done: kit.Msg("web.studio.deleted"),
	})
}

// alsoText names the boards a tile stands on besides the one it is listed under, or is empty.
func alsoText(ctx context.Context, places []studio.Place) string {
	if len(places) < 2 {
		return ""
	}
	first := i18n.Str("place", placeName(ctx, places[1]))
	switch len(places) {
	case 2:
		return i18n.T(ctx, "web.studio.alsoOne", first)
	case 3:
		return i18n.T(ctx, "web.studio.alsoTwo", first, i18n.Str("other", placeName(ctx, places[2])))
	}
	return i18n.T(ctx, "web.studio.alsoMany", first, design.Count("count", len(places)-2))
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

// kinds are what a tile can start as.
var kinds = []studio.Kind{studio.Figure, studio.Records, studio.Chart, studio.Note, studio.Picture, studio.Table, studio.Steps}

// starts is what a new tile can begin with: something ready, or a kind.
func (p *page) starts(ctx context.Context, asked address) h.Node {
	ready := design.Read(ctx, p.Made.Ready)
	leads := func(from string) string { return address{edit: design.OpenNew, from: from, place: asked.place}.href() }
	return design.Record(ctx, design.RecordOpts{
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
