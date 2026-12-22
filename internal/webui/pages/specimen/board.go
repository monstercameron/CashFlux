// SPDX-License-Identifier: MIT

package specimen

import (
	"context"
	"errors"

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
