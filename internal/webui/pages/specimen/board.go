// SPDX-License-Identifier: MIT

package specimen

import (
	"context"
	"errors"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func boardParts() []part {
	return []part{
		{"board", "A board of tiles", boardView},
		{"arranger", "Arranging tiles, with &edit=tiles", arrangerView},
		{"board-wall", "Several boards of tiles that open and have a menu", wallView},
		{"board-empty", "A board without tiles", emptyBoardView},
	}
}

func boardView(ctx context.Context, _ *router.Context) h.Node {
	return show(ctx, design.Board(ctx, design.BoardOpts{Label: kit.Lit("Tiles"), Tile: specimenTile, Tiles: rx.Const([]design.Placed{
		{ID: "worth", Size: design.TileSmall}, {ID: "debt", Size: design.TileSmall}, {ID: "bills", Size: design.TileHalf},
		{ID: "budgets", Size: design.TileHalf}, {ID: "goals", Size: design.TileHalf},
		{ID: "todo", Size: design.TileFull},
		{ID: "broken", Size: design.TileHalf}, {ID: "faulty", Size: design.TileSmall},
	})}))
}

// wallView shows many tiles below their titles, as Studio does. A tile opens wherever it is pressed.
func wallView(ctx context.Context, _ *router.Context) h.Node {
	wall := func(title string, sizes ...design.TileSize) h.Node {
		placed := make([]design.Placed, len(sizes))
		for i, size := range sizes {
			placed[i] = design.Placed{ID: strconv.Itoa(i), Size: size, Lines: 14}
		}
		return design.Board(ctx, design.BoardOpts{
			Title: kit.Lit(title), Count: rx.Const(len(sizes)), Near: true, Short: true, Tiles: rx.Const(placed),
			Tile: func(_ context.Context, id string) design.Tile {
				return design.Tile{
					Title: kit.Lit("Where the money for the house went, " + id), Open: "?view=board-wall&open=" + id, Body: rowsBody(plainRows(8)),
					Menu: []widgets.MenuEntry{{ID: "copy", Label: kit.Lit("Copy")}, {ID: "remove", Label: kit.Lit("Remove"), Tone: widgets.ToneDanger}},
				}
			},
		})
	}
	return show(ctx, wall("On Side hustle", design.TileSmall, design.TileSmall, design.TileHalf, design.TileHalf, design.TileHalf),
		wall("Not on a page", design.TileHalf, design.TileHalf, design.TileFull))
}

func plainRows(count int) []design.Row {
	rows := make([]design.Row, count)
	for i := range rows {
		rows[i] = design.Row{ID: strconv.Itoa(i), Title: "Payment " + strconv.Itoa(i+1), Facts: []design.Fact{{Text: "Dec " + strconv.Itoa(i+1)}}, Total: usd(12000)}
	}
	return rows
}

func emptyBoardView(ctx context.Context, _ *router.Context) h.Node {
	return show(ctx, design.Board(ctx, design.BoardOpts{Label: kit.Lit("Tiles"), Tiles: rx.Const([]design.Placed(nil)), OnAdd: func() {}}))
}

func says(key string, parts ...design.Part) rx.Getter[*design.Sentence] {
	s := design.Say(key, parts...)
	return rx.Const(&s)
}

func rowsBody(rows []design.Row) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Lit("Records"), Rows: rx.Const(rows)})
	}
}

func specimenTile(_ context.Context, id string) design.Tile {
	leadsTo := func(label, href string) *widgets.Action {
		return &widgets.Action{ID: "all", Label: kit.Lit(label), Href: href}
	}
	switch id {
	case "worth":
		return design.Tile{Title: kit.Lit("Net worth"), Link: leadsTo("Details", "/networth"), Says: says("web.specimen.figure", design.Figure("amount", "$11,234,480.00", design.Plain))}
	case "debt":
		return design.Tile{Title: kit.Lit("Debt"), Link: leadsTo("Plan", "/debt"), Says: says("web.specimen.figure", design.Figure("amount", "$1,848.20", design.Plain))}
	case "bills":
		return design.Tile{Title: kit.Lit("Bills this week"), Link: leadsTo("All bills", "/recurring"), Body: rowsBody(accountRows()[:3])}
	case "budgets":
		return design.Tile{Title: kit.Lit("Budgets in December"), Link: leadsTo("All budgets", "/budgets"),
			Says: says("web.specimen.answer", design.Figure("amount", "$42", design.Watch), design.Word("day", "Dec 31")), Body: rowsBody(budgetRows()[:3])}
	case "goals":
		return design.Tile{Title: kit.Lit("Goals"), Empty: rx.Const(&widgets.EmptyOpts{Title: kit.Lit("No goals yet"),
			Text: kit.Lit("Save for something, a little every month."), Actions: []widgets.Action{ghost("add", "Add a goal")}})}
	case "todo":
		return design.Tile{Title: kit.Lit("To-do"), Link: leadsTo("All to-dos", "/todo"), Body: rowsBody(taskGroup())}
	case "broken":
		return design.Tile{Title: kit.Lit("Spending by category, compared with last year"), Failed: rx.Const(errors.New("no answer")), Retry: func() {}}
	}
	var none []design.Row
	return design.Tile{Title: kit.Lit(none[0].Title)} // A mistake. The board has to live with it.
}

// taskGroup are a few to-dos whose ticks do nothing.
func taskGroup() []design.Row {
	return todoRows(rx.NewEqual([]string{"filters"}, same), rx.Untracked())
}
