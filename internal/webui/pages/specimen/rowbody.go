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

// nestedView has rows below rows, records that are on or off, and a row as a card.
func nestedView(ctx context.Context, _ *router.Context) h.Node {
	folded, on := rx.NewEqual([]string{"fun"}, same), rx.NewEqual([]string{"coffee"}, same)
	below := func(rows ...design.Row) []design.Row { return rows }
	categories := func(t *rx.Track) []design.Row {
		groceries, dining, clothes := budgetRows()[0], budgetRows()[1], budgetRows()[2]
		dining.Menu = []widgets.MenuEntry{entry("edit", "Edit")}
		rows := []design.Row{
			{ID: "food", Title: "Food", Href: "?open=food", Total: usd(81000), Rows: below(groceries, dining), FoldLabel: "Subcategories of Food"},
			{ID: "fun", Title: "Fun", Href: "?open=fun", Total: usd(4000), Rows: below(clothes), FoldLabel: "Subcategories of Fun"},
			{ID: "rent", Title: "Rent", Href: "?open=rent", Total: usd(165000), Menu: []widgets.MenuEntry{entry("edit", "Edit")}},
		}
		for i := range rows {
			rows[i].Folded = slices.Contains(folded.Get(t), rows[i].ID)
		}
		return rows
	}
	rule := func(t *rx.Track, id, title, detail string) design.Row {
		return design.Row{ID: id, Title: title, Href: "?open=" + id, Detail: detail, Menu: []widgets.MenuEntry{entry("edit", "Edit")}, Switch: &design.Switch{
			On: slices.Contains(on.Get(t), id), Label: "Use " + title, Set: func(want bool) { on.Set(without(on.Peek(), id, want)) },
		}}
	}
	rules := func(t *rx.Track) []design.Row {
		return []design.Row{
			rule(t, "coffee", "Coffee shops are Dining out", "Sorted 12 transactions this month"),
			rule(t, "stores", "Purchases at the big store on Whitmore Boulevard above $200 are household goods", "Not used yet"),
		}
	}
	return show(ctx,
		design.Rows(ctx, design.RowsOpts{Title: kit.Lit("Categories"), Label: kit.Lit("Categories"), Rows: categories,
			OnFold: func(id string, want bool) { folded.Set(without(folded.Peek(), id, want)) }}),
		design.Rows(ctx, design.RowsOpts{Title: kit.Lit("Rules"), Label: kit.Lit("Rules"), Rows: rules}),
		widgets.Panel(ctx, widgets.PanelOpts{Common: kit.Common{AriaLabel: kit.Lit("A card")}, Body: func(ctx context.Context) h.Node {
			return design.RowBody(ctx, accountRows()[1])
		}}),
	)
}
