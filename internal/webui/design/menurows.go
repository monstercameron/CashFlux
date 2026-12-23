// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// MenuPart is a group of the menu as MenuRows lists it, or an entry of a group.
type MenuPart struct {
	ID, Title, Detail string
	Shown             bool
	Parts             []MenuPart
}

// MenuRowsOpts parameterises MenuRows. Every function saves at once and offers Undo.
type MenuRowsOpts struct {
	Parts rx.Getter[[]MenuPart]
	// Show shows or hides a group, or with an entry that one.
	Show func(group, entry string, shown bool)
	// Move gives a part the place of its neighbour.
	Move func(group, entry, neighbour string)
	// More are further commands.
	More func(group, entry string) []widgets.MenuEntry
}

// MenuRows arranges the PageMenu: each part has a switch that shows it, and a menu with its place and
// everything else. It works the same with a finger, a mouse, a keyboard and a screen reader.
func MenuRows(ctx context.Context, o MenuRowsOpts) h.Node {
	open := rx.New("") // one group at a time, so that the list stays short
	place := &movedPart{}
	place.announce(ctx, o.Parts)
	return Rows(ctx, RowsOpts{
		Plain: true, Label: kit.Msg("web.menu.parts"),
		Rows: func(t *rx.Track) []Row {
			groups := o.Parts(t)
			out := make([]Row, len(groups))
			for i, group := range groups {
				row := o.row(ctx, place, groups, i, "")
				row.Folded, row.FoldLabel = open.Get(t) != group.ID, i18n.T(ctx, "web.menu.pages", i18n.Str("name", group.Title))
				for j := range group.Parts {
					row.Rows = append(row.Rows, o.row(ctx, place, group.Parts, j, group.ID))
				}
				out[i] = row
			}
			return out
		},
		OnFold: func(id string, folded bool) {
			if folded {
				id = ""
			}
			open.Set(id)
		},
	})
}

// row is part i of parts, which are the entries of a group, or the groups themselves.
func (o MenuRowsOpts) row(ctx context.Context, moved *movedPart, parts []MenuPart, i int, of string) Row {
	part, id := parts[i], parts[i].ID
	group, entry := part.ID, ""
	if of != "" {
		group, entry, id = of, part.ID, of+"/"+part.ID
	}
	var menu []widgets.MenuEntry
	step := func(name, label string, to int) {
		if to < 0 || to >= len(parts) {
			return
		}
		menu = append(menu, widgets.MenuEntry{ID: name, Label: kit.Msg(label), OnSelect: func() {
			moved.group, moved.entry = group, entry
			o.Move(group, entry, parts[to].ID)
		}})
	}
	step("up", "web.menu.up", i-1)
	step("down", "web.menu.down", i+1)
	return Row{
		ID: id, Title: part.Title, Detail: part.Detail, Menu: append(menu, o.More(group, entry)...),
		Switch: &Switch{On: part.Shown, Label: i18n.T(ctx, "web.menu.shown", i18n.Str("name", part.Title)), Set: func(on bool) { o.Show(group, entry, on) }},
	}
}

// movedPart is the part whose new place is still to be said.
type movedPart struct{ group, entry string }

func (m *movedPart) announce(ctx context.Context, all rx.Getter[[]MenuPart]) {
	rx.WatchSync(ctx, func(t *rx.Track) {
		parts, id := all(t), m.group
		if id == "" {
			return
		}
		at := func(id string) int { return slices.IndexFunc(parts, func(p MenuPart) bool { return p.ID == id }) }
		if m.entry != "" {
			group := at(id)
			if group < 0 {
				return
			}
			parts, id = parts[group].Parts, m.entry
		}
		place := at(id)
		if place < 0 {
			return
		}
		m.group, m.entry = "", ""
		text := i18n.T(ctx, "web.board.place", i18n.Str("tile", parts[place].Title), i18n.Int("place", place+1), i18n.Int("count", len(parts)))
		rx.AfterCommit(ctx, func() { a11y.Announce(ctx, text, a11y.Polite) })
	})
}
