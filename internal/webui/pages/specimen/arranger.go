// SPDX-License-Identifier: MIT

package specimen

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// arrangerView is a board with its drawer. Its buttons work, except the ready-made sets.
func arrangerView(ctx context.Context, rc *router.Context) h.Node {
	both, all := []design.TileSize{design.TileHalf, design.TileFull}, []design.TileSize{design.TileSmall, design.TileHalf, design.TileFull}
	never := func(_, _ []design.BoardChoice) bool { return false }
	on := rx.NewEqual([]design.BoardChoice{
		{Placed: design.Placed{ID: "worth", Size: design.TileSmall}, Title: "Net worth", Sizes: all},
		{Placed: design.Placed{ID: "bills", Size: design.TileHalf}, Title: "Bills this week", Sizes: both, Options: true},
		{Placed: design.Placed{ID: "budgets", Size: design.TileHalf}, Title: "Budgets in December, and what is left of them for the children", Sizes: both},
		{Placed: design.Placed{ID: "todo", Size: design.TileFull}, Title: "To-do", Own: true},
	}, never)
	off := rx.NewEqual([]design.BoardChoice{
		{Placed: design.Placed{ID: "debt", Size: design.TileSmall}, Title: "Debt", Sizes: all},
		{Placed: design.Placed{ID: "goals", Size: design.TileHalf}, Title: "Goals", Sizes: both},
	}, never)
	index := func(list []design.BoardChoice, id string) int {
		return slices.IndexFunc(list, func(c design.BoardChoice) bool { return c.ID == id })
	}
	take := func(from, to *rx.Signal[[]design.BoardChoice], id string) {
		i := index(from.Peek(), id)
		to.Set(append(slices.Clone(to.Peek()), from.Peek()[i]))
		from.Set(slices.Delete(slices.Clone(from.Peek()), i, i+1))
	}
	edit := func(change func(list []design.BoardChoice)) {
		list := slices.Clone(on.Peek())
		change(list)
		on.Set(list)
	}
	arranger := func(ctx context.Context, _ string, _ func()) h.Node {
		return design.Arranger(ctx, design.ArrangerOpts{
			On: on.Get, Off: off.Get, Options: func(string) {},
			Sets: []widgets.MenuEntry{entry("standard", "Standard"), entry("payday", "Payday")}, OnSet: func(string) {},
			Move: func(id, neighbour string) {
				edit(func(list []design.BoardChoice) {
					i, j := index(list, id), index(list, neighbour)
					list[i], list[j] = list[j], list[i]
				})
			},
			Resize: func(id string, size design.TileSize) {
				edit(func(list []design.BoardChoice) { list[index(list, id)].Size = size })
			},
			Add: func(id string) { take(off, on, id) }, Remove: func(id string) { take(on, off, id) },
		})
	}
	placed := func(t *rx.Track) []design.Placed {
		var out []design.Placed
		for _, c := range on.Get(t) {
			out = append(out, c.Placed)
		}
		return out
	}
	return show(ctx, design.Board(ctx, design.BoardOpts{Label: kit.Lit("Tiles"), Tile: specimenTile, Tiles: placed}),
		design.Drawer(ctx, design.DrawerOpts{
			Key: func(t *rx.Track) string { return rc.Query(t, "edit") }, Close: func() { rc.SetQuery("edit", "") },
			Title: func(string) kit.Text { return kit.Lit("Tiles") }, Body: arranger,
		}))
}
