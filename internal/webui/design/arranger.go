// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// BoardChoice is a tile as the Arranger lists it.
type BoardChoice struct {
	Placed
	Title string
	// Sizes are the ones that suit the tile. With fewer than two there is nothing to choose.
	Sizes []TileSize
	// Options says that the tile has some. Own is a tile the person made: it is deleted and not
	// only taken off.
	Options, Own bool
}

// ArrangerOpts parameterises Arranger. Every function saves at once and offers Undo.
type ArrangerOpts struct {
	// On are the tiles on the board in their order, Off the ones that could be.
	On, Off rx.Getter[[]BoardChoice]
	// Sets are ready-made boards. Nil offers none.
	Sets  []widgets.MenuEntry
	OnSet func(id string)
	// Move gives a tile the place of its neighbour.
	Move                 func(id, neighbourID string)
	Resize               func(id string, size TileSize)
	Add, Remove, Options func(id string)
	// More are further entries for the menu of a tile, such as a link to where it is made.
	More func(id string) []widgets.Action
	// Extra draws optional content below the available tiles list and above the footer actions.
	Extra func(context.Context) h.Node
	// BuildHref overrides where "Build a tile" leads; empty defaults to "/studio".
	BuildHref string
}

// Arranger moves, sizes, adds and takes off the tiles of a Board, for a drawer beside it. It is a
// list with buttons and not a mode of the board, so it works the same with a finger, a mouse, a
// keyboard and a screen reader.
func Arranger(ctx context.Context, o ArrangerOpts) h.Node {
	a := &arranger{ArrangerOpts: o, rc: router.From(ctx)}
	a.announceMoves(ctx)
	items := []h.Item{
		arrangerStyle.Sheet(),
		Rows(ctx, RowsOpts{Plain: true, Label: kit.Msg("web.board.arrange"), Groups: func(t *rx.Track) []Group { return a.groups(ctx, t) }}),
	}
	if o.Extra != nil {
		if extra := o.Extra(ctx); extra != nil {
			items = append(items, extra)
		}
	}
	items = append(items, a.end(ctx))
	return h.Div(items...)
}

type arranger struct {
	ArrangerOpts
	rc *router.Context
	// moving is the tile whose new place is still to be announced.
	moving guarded[string]
}

func (a *arranger) groups(ctx context.Context, t *rx.Track) []Group {
	Tongue(ctx)(t)
	on := Group{ID: "on", Title: i18n.T(ctx, "web.board.on")}
	tiles := a.On(t)
	for i, tile := range tiles {
		on.Rows = append(on.Rows, a.placedRow(ctx, tiles, i, tile))
	}
	if len(tiles) == 0 {
		on.Note = i18n.T(ctx, "web.board.empty")
	}
	off := Group{ID: "off", Title: i18n.T(ctx, "web.board.off")}
	for _, tile := range a.Off(t) {
		off.Rows = append(off.Rows, Row{ID: tile.ID, Title: tile.Title, compact: true, Actions: []widgets.Action{{
			ID: "add", Label: kit.Msg("web.board.add"), Variant: kit.Outline, OnClick: func() { a.Add(tile.ID) },
		}}, ActionLabels: []kit.Text{kit.Msg("web.board.addTile", Named("tile", tile.Title))}})
	}
	if len(off.Rows) == 0 {
		return []Group{on}
	}
	return []Group{on, off}
}

// placedRow is a tile on the board, with its arrows always in sight.
func (a *arranger) placedRow(ctx context.Context, tiles []BoardChoice, i int, tile BoardChoice) Row {
	arrow := func(id, label string, icon Icon, to int) widgets.Action {
		there := to >= 0 && to < len(tiles)
		return widgets.Action{
			ID: id, Label: kit.Msg(label, Named("tile", tile.Title)), Leading: icon.Draw, Variant: kit.Ghost,
			Disabled: rx.Const(!there), OnClick: func() {
				if there {
					a.moving.set(tile.ID)
					a.Move(tile.ID, tiles[to].ID)
				}
			},
		}
	}
	return Row{ID: tile.ID, Title: tile.Title, compact: true, Menu: a.menu(tile), Actions: []widgets.Action{
		arrow("up", "web.board.up", IconUp, i-1), arrow("down", "web.board.down", IconDown, i+1),
	}}
}

func (a *arranger) menu(tile BoardChoice) []widgets.MenuEntry {
	var out []widgets.MenuEntry
	if len(tile.Sizes) > 1 {
		out = append(out, widgets.MenuEntry{ID: "width", Label: kit.Msg("web.board.width"), Heading: true})
		for _, size := range tile.Sizes {
			out = append(out, widgets.MenuEntry{
				ID: string(size), Label: kit.Msg("web.board." + string(size)), Radio: true, Checked: rx.Const(tile.Size == size),
				OnSelect: func() { a.Resize(tile.ID, size) },
			})
		}
		out = append(out, widgets.MenuEntry{ID: "rule", Separator: true})
	}
	if tile.Options {
		out = append(out, widgets.MenuEntry{ID: "options", Label: kit.Msg("web.board.options"), OnSelect: func() { a.Options(tile.ID) }})
	}
	if a.More != nil {
		for _, action := range a.More(tile.ID) {
			out = append(out, menuEntry(a.rc, action))
		}
	}
	remove := widgets.MenuEntry{ID: "remove", Label: kit.Msg("web.board.remove"), OnSelect: func() { a.Remove(tile.ID) }}
	if tile.Own {
		remove.Label, remove.Tone = kit.Msg("web.board.delete"), widgets.ToneDanger
	}
	return append(out, remove)
}

// menuEntry is an action in a menu, whose entries cannot be links.
func menuEntry(rc *router.Context, action widgets.Action) widgets.MenuEntry {
	return widgets.MenuEntry{ID: action.ID, Label: action.Label, Disabled: action.Disabled, OnSelect: func() {
		if action.OnClick != nil {
			action.OnClick()
		}
		if action.Href != "" {
			goTo(rc, action.Href)
		}
	}}
}

// end offers a whole new board, or a tile nobody has thought of.
func (a *arranger) end(ctx context.Context) h.Node {
	parts := []h.Item{arrangerEnd.Sheet()}
	if len(a.Sets) > 0 {
		parts = append(parts, Menu(ctx, widgets.MenuOpts{
			Common: kit.Common{Size: kit.SizeSm}, Label: kit.Msg("web.board.sets"), Items: a.Sets, OnSelect: a.OnSet, Variant: kit.Outline, Placement: a11y.TopStart,
		}))
	}
	buildHref := a.BuildHref
	if buildHref == "" {
		buildHref = "/studio"
	}
	return h.Div(append(parts, Button(ctx, kit.ButtonOpts{
		Common: kit.Common{Size: kit.SizeSm}, Label: kit.Msg("web.board.build"), Href: buildHref, Variant: kit.Ghost,
	}))...)
}

// announceMoves says where a tile is after somebody moved it, because the board that shows it is
// behind the drawer.
func (a *arranger) announceMoves(ctx context.Context) {
	rx.WatchSync(ctx, func(t *rx.Track) {
		tiles, id := a.On(t), a.moving.get()
		place := slices.IndexFunc(tiles, func(c BoardChoice) bool { return c.ID == id })
		if place < 0 {
			return
		}
		a.moving.set("")
		text := i18n.T(ctx, "web.board.place", Named("tile", tiles[place].Title), i18n.Int("place", place+1), Count("count", len(tiles)))
		rx.AfterCommit(ctx, func() { a11y.Announce(ctx, text, a11y.Polite) })
	})
}
