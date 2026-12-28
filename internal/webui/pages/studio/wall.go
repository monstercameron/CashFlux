// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/stopgap"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// tileBatcher is implemented by studio.service so the wall evaluates all tiles in one kernel query.
type tileBatcher interface {
	ShowTiles(ctx context.Context, ids []string, view studio.View) (map[string]studio.Shown, error)
}

// shownMap reads precomputed wall tile outputs from OpenWallStart/OpenWall or ShowTiles without
// json-marshaling Shown on every render.
type shownMap struct {
	get   func(*rx.Track) (map[string]studio.Shown, bool)
	keyOf func(*rx.Track, string) string
}

// wall shows the tiles themselves, because a tile is known by how it looks: a board for each board
// they stand on. A tile is worked out and drawn when it comes near the window.
func (p *page) wall(ctx context.Context, found rx.Getter[studio.TileList]) h.Node {
	batch := p.wallBatch(ctx, found)
	board := func(t *rx.Track, id string) studio.BoardTiles {
		for _, one := range found(t).Boards {
			if one.Place.ID == id {
				return one
			}
		}
		return studio.BoardTiles{}
	}
	places := func(t *rx.Track) []string {
		var out []string
		for _, one := range found(t).Boards {
			out = append(out, one.Place.ID)
		}
		return out
	}
	language := design.Tongue(ctx)
	return h.Div(ds.ColStack, h.ForSlice(places, func(id string) string { return id }, nil, func(ctx context.Context, item rx.Read[string], idx rx.Read[int]) h.Node {
		place := item.Peek()
		title := kit.Fn(func(t *rx.Track) string { language(t); return boardTitle(ctx, board(t, place).Place) })
		build := func(ctx context.Context) h.Node {
			return design.Board(ctx, design.BoardOpts{
				Title: title,
				Count: func(t *rx.Track) int { return len(board(t, place).Tiles) },
				Near:  true, Short: true,
				Tiles: func(t *rx.Track) []design.Placed {
					tiles := board(t, place).Tiles
					out := make([]design.Placed, len(tiles))
					for i, tile := range tiles {
						out[i] = design.Placed{ID: tile.ID, Size: sizeOnWall(tile), Lines: roomFor(tile.Kind)}
					}
					return out
				},
				Tile: func(ctx context.Context, id string) design.Tile {
					return p.onWall(ctx, func(t *rx.Track) studio.TileRow {
						for _, tile := range board(t, place).Tiles {
							if tile.ID == id {
								return tile
							}
						}
						return studio.TileRow{}
					}, found(rx.Untracked()).CanEdit, batch)
				},
			})
		}
		if idx.Peek() == 0 {
			return build(ctx)
		}
		wide, narrow := boardRoomLines(board(rx.Untracked(), place).Tiles)
		return nearBoard(ctx, title, wide, narrow, p.requestFull, build)
	}))
}

func (p *page) wallBatch(ctx context.Context, found rx.Getter[studio.TileList]) *shownMap {
	if p.started != nil || p.opened != nil {
		startVer, fullVer := rx.New(0), rx.New(0)
		if p.started != nil {
			rx.WatchSync(ctx, func(t *rx.Track) {
				if _, ok := p.started.Get(t); ok {
					startVer.Set(startVer.Peek() + 1)
				}
			})
		}
		if p.opened != nil {
			rx.WatchSync(ctx, func(t *rx.Track) {
				if all, ok := p.opened.Get(t); ok && all.loaded {
					fullVer.Set(fullVer.Peek() + 1)
				}
			})
		}
		return &shownMap{
			get: func(t *rx.Track) (map[string]studio.Shown, bool) {
				if p.opened != nil && (p.needFull == nil || p.needFull.Get(t)) {
					if all, ok := p.opened.Get(t); ok && all.loaded {
						return all.open.Shown, true
					}
				}
				if p.started != nil {
					st, ok := p.started.Get(t)
					return st.Shown, ok
				}
				return nil, false
			},
			keyOf: func(t *rx.Track, id string) string {
				if p.started != nil {
					if st, ok := p.started.Get(t); ok {
						if _, has := st.Shown[id]; has {
							return "s" + strconv.Itoa(startVer.Get(t))
						}
					}
				}
				return "f" + strconv.Itoa(fullVer.Get(t))
			},
		}
	}
	batcher, ok := p.Made.(tileBatcher)
	if !ok {
		return nil
	}
	idsKey := func(t *rx.Track) string {
		var ids []string
		for _, one := range found(t).Boards {
			for _, tile := range one.Tiles {
				ids = append(ids, tile.ID)
			}
		}
		slices.Sort(ids)
		return strings.Join(slices.Compact(ids), "\x00")
	}
	readBatch := design.ReadBy(ctx, idsKey, func(ctx context.Context, key string) (map[string]studio.Shown, error) {
		if key == "" {
			return map[string]studio.Shown{}, nil
		}
		return batcher.ShowTiles(ctx, strings.Split(key, "\x00"), studio.View{})
	})
	ver := rx.New(0)
	rx.WatchSync(ctx, func(t *rx.Track) {
		if _, ok := readBatch.Get(t); ok {
			ver.Set(ver.Peek() + 1)
		}
	})
	return &shownMap{
		get:   readBatch.Get,
		keyOf: func(t *rx.Track, _ string) string { return strconv.Itoa(ver.Get(t)) },
	}
}

// tileFrameLines is what a tile takes besides its body: its head, its padding and the gap below it.
const tileFrameLines = 4

// boardRoomLines estimates a deferred secondary board's height in line-height units for both a
// two-column desktop grid and a single-column phone layout without measuring layout before paint.
func boardRoomLines(tiles []studio.TileRow) (wide, narrow int) {
	var col [2]int
	for _, tile := range tiles {
		lines := roomFor(tile.Kind) + tileFrameLines
		narrow += lines
		if sizeOnWall(tile) == design.TileSmall {
			lines = (lines + 1) / 2 // two of them share a column
		}
		if col[0] <= col[1] {
			col[0] += lines
		} else {
			col[1] += lines
		}
	}
	wide = max(col[0], col[1])
	return max(wide, 6), max(narrow, 6)
}

// nearBoard defers mounting secondary boards (their tile panels, menus, and resize observers)
// until they enter the viewport, print, find-in-page, or receive focus.
func nearBoard(ctx context.Context, title kit.Text, wideLines, narrowLines int, onExpand func(), build func(context.Context) h.Node) h.Node {
	show := rx.New(false)
	expand := func() {
		if !show.Peek() {
			if onExpand != nil {
				onExpand()
			}
			show.Set(true)
		}
	}
	return h.Div(
		h.OnWindow("beforeprint", func(h.Event) { expand() }),
		h.OnWindow("hashchange", func(h.Event) { expand() }),
		h.OnWindow("keydown", func(e h.Event) {
			if (e.CtrlKey() || e.MetaKey()) && !e.AltKey() && (e.Key() == "f" || e.Key() == "F") {
				expand()
			}
		}),
		h.On("pointerdown", func(h.Event) { expand() }),
		h.On("focusin", func(h.Event) { expand() }),
		h.On("keydown", func(h.Event) { expand() }),
		h.OnMount(func(ctx context.Context, el *h.ElRef) {
			stopgap.AfterFirstPaint(ctx, func() {
				if ctx.Err() != nil || show.Peek() {
					return
				}
				near := stopgap.NearWindow(ctx, el, design.SecondaryBoardNearWindow)
				rx.WatchSync(ctx, func(t *rx.Track) {
					if near(t) {
						expand()
					}
				})
			})
		}),
		h.IfElse(show.Get, build, func(ctx context.Context) h.Node {
			return design.Panel(ctx, widgets.PanelOpts{
				Title: title, HeadingLevel: 2,
				Body: func(context.Context) h.Node { return design.BoardRoom(wideLines, narrowLines) },
			})
		}),
	)
}

// boardTitle is the head of the tiles of one board: "On Side hustle".
func boardTitle(ctx context.Context, place studio.Place) string {
	if place.ID == "" {
		return i18n.T(ctx, "web.studio.onNone")
	}
	return i18n.T(ctx, "web.studio.onOne", i18n.Str("place", placeName(ctx, place)))
}

// sizeOnWall gives a small tile its size and every other one half the wall, however wide it is on its
// board: people look for a tile here, they do not read it.
func sizeOnWall(tile studio.TileRow) design.TileSize {
	if tile.Width == studio.Small {
		return design.TileSmall
	}
	return design.TileHalf
}

// roomFor is about how many lines a tile of this kind takes with its sentence, measured at 360 and 1280 px, so
// that little moves when it is drawn.
func roomFor(kind studio.Kind) int {
	switch kind {
	case studio.Figure:
		return 2
	case studio.Chart, studio.Picture:
		return 11
	case studio.Records, studio.Table:
		return 10
	}
	return 7
}

// onWall is one tile of the wall. All of it leads to its form.
func (p *page) onWall(ctx context.Context, row rx.Getter[studio.TileRow], canEdit bool, batch *shownMap) design.Tile {
	first := row(rx.Untracked())
	tile := design.Tile{
		Title: kit.Fn(func(t *rx.Track) string { return row(t).Title }), Open: changeTile(first.ID).href(),
		Body: func(ctx context.Context) h.Node {
			var content func(context.Context) h.Node
			if batch != nil {
				ready := func(t *rx.Track) bool {
					all, ok := batch.get(t)
					if !ok {
						return false
					}
					_, has := all[first.ID]
					return has
				}
				content = func(ctx context.Context) h.Node {
					return h.IfElse(ready, func(ctx context.Context) h.Node {
						return p.smallKeyed(ctx, func(t *rx.Track) studio.Shown {
							all, _ := batch.get(t)
							return all[first.ID]
						}, func(t *rx.Track) string {
							return batch.keyOf(t, first.ID)
						})
					}, func(ctx context.Context) h.Node {
						return widgets.Skeleton(ctx, widgets.SkeletonOpts{Lines: roomFor(first.Kind)})
					})
				}
			} else {
				data := design.Read(ctx, func(ctx context.Context) (studio.Shown, error) { return p.Made.Tile(ctx, first.ID, studio.View{}) })
				content = func(ctx context.Context) h.Node {
					return design.Load(ctx, design.LoadOpts[studio.Shown]{Data: data, Lines: roomFor(first.Kind), View: p.small})
				}
			}
			return stacked(ctx,
				content,
				func(ctx context.Context) h.Node {
					language := design.Tongue(ctx)
					also := func(t *rx.Track) string { language(t); return alsoText(ctx, row(t).Places) }
					return h.If(func(t *rx.Track) bool { return also(t) != "" }, func(context.Context) h.Node { return h.P(ds.Muted, h.Text(also)) })
				})
		},
	}
	if isDamaged(first.Trouble) {
		tile.Open = ""
	}
	if canEdit {
		tile.Menu = p.tileMenu(first)
	}
	return tile
}

// small is what a tile shows on the wall.
func (p *page) small(ctx context.Context, now rx.Getter[studio.Shown]) h.Node {
	return p.smallKeyed(ctx, now, func(t *rx.Track) string { return shape(now(t)) })
}

func (p *page) smallKeyed(ctx context.Context, now rx.Getter[studio.Shown], key rx.Getter[string]) h.Node {
	language := design.Tongue(ctx)
	return h.Key(func(t *rx.Track) string { return language(t) + "\x00" + key(t) }, func(ctx context.Context, _ string) h.Node {
		shown := now(rx.Untracked())
		// What fails says why in its own place.
		if nothing := emptyText(ctx, shown, false); nothing != nil {
			return h.P(nothing.Title.Node(ctx))
		}
		look := source{picture: p.Picture, short: true}.still(ctx, brief(shown))
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{look.sentence, look.body}})
	})
}

// mostSample is how many rows, paragraphs or parts of a tile the wall shows.
const mostSample = 3

// wideTable is how many columns make the rows of a table so high that one less of them fits.
const wideTable = 5

// brief is what a tile shows without what does not fit in a small picture of it. What is left out is
// counted.
func brief(shown studio.Shown) studio.Shown {
	if left := len(shown.Rows) - mostSample; left > 0 {
		shown.Rows, shown.More = shown.Rows[:mostSample], shown.More+left
	}
	most := mostSample
	if len(shown.File.Columns) >= wideTable {
		most--
	}
	if len(shown.File.Cells) > most {
		shown.File.Cells, shown.More = shown.File.Cells[:most], shown.File.Count-most
	}
	shown.Text = shown.Text[:min(len(shown.Text), mostSample)]
	parts := make([]studio.Shown, min(len(shown.Parts), mostSample))
	for i := range parts {
		parts[i] = brief(shown.Parts[i])
	}
	shown.Parts = parts
	return shown
}
