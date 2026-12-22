// SPDX-License-Identifier: MIT

package specimen

import (
	"context"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func groupParts() []part {
	return []part{
		{"groups", "Groups: sums, folding, counts", groupsView},
		{"groups-limit", "Groups: a shortened list says how many more", limitedView},
		{"groups-tasks", "Groups: ticking and what the focus does", taskGroupsView},
	}
}

func same(a, b []string) bool { return slices.Equal(a, b) }

// without returns ids with one more or one less.
func without(ids []string, id string, add bool) []string {
	out := slices.DeleteFunc(slices.Clone(ids), func(s string) bool { return s == id })
	if add {
		out = append(out, id)
	}
	return out
}

func groupsView(ctx context.Context, _ *router.Context) h.Node {
	folded := rx.NewEqual([]string{"owe"}, same)
	rows := accountRows()
	groups := func(t *rx.Track) []design.Group {
		out := []design.Group{
			{ID: "cash", Title: "Cash and savings", Note: "$11,741.18 and €1,100.00", Total: usd(1292918), Rows: rows[:2]},
			{ID: "property", Title: "Property and other things of value", Note: "Last 12 months", Total: usd(1123448000, "CHF"), Rows: rows[2:4],
				Action: &widgets.Action{ID: "add", Label: kit.Lit("Add property"), Variant: kit.Ghost}},
			{ID: "owe", Title: "Cards and loans", Count: 1, Total: usd(-184820), Rows: rows[4:5]},
		}
		for i := range out {
			out[i].Folded = slices.Contains(folded.Get(t), out[i].ID)
		}
		return out
	}
	fold := func(id string, want bool) { folded.Set(without(folded.Peek(), id, want)) }
	return show(ctx,
		design.Rows(ctx, design.RowsOpts{Title: kit.Lit("You own"), Total: rx.Const(usd(1124556098)), Label: kit.Lit("Accounts"), Groups: groups, OnFold: fold}),
		design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Budgets"), Groups: rx.Const([]design.Group{
			{ID: "look", Title: "Needs a look", Rows: budgetRows()[:2]}, {ID: "track", Title: "On track", Rows: budgetRows()[2:4]},
		})}),
	)
}

func limitedView(ctx context.Context, _ *router.Context) h.Node {
	buttons := func(variant kit.Variant) []design.Row {
		rows := accountRows()
		for i := range rows {
			rows[i].Menu, rows[i].Actions = nil, []widgets.Action{{ID: "pay", Label: kit.Lit("Record payment"), Variant: variant}}
		}
		return rows
	}
	return show(ctx,
		design.Rows(ctx, design.RowsOpts{Title: kit.Lit("Late payments"), Total: rx.Const(usd(1124556098)), Rows: rx.Const(buttons(kit.Outline)), Limit: 2,
			MoreText: func(_ string, count int) string { return strconv.Itoa(count) + " more late payments" }}),
		design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Accounts"), Limit: 2, Groups: rx.Const([]design.Group{
			{ID: "house", Title: "Household", Total: usd(146700035), Rows: accountRows(), Action: &widgets.Action{ID: "add", Label: kit.Lit("Add person"), Variant: kit.Outline}},
			{ID: "ana", Title: "Ana", Rows: buttons(kit.Ghost), Action: &widgets.Action{ID: "all", Label: kit.Lit("Pay all"), Variant: kit.Ghost}},
		})}),
	)
}

func taskGroupsView(ctx context.Context, _ *router.Context) h.Node {
	done, folded := rx.NewEqual([]string{"filters"}, same), rx.NewEqual([]string{"done"}, same)
	groups := func(t *rx.Track) []design.Group {
		open := design.Group{ID: "late", Title: "Late", Action: &widgets.Action{ID: "today", Label: kit.Lit("Move all to today"), Variant: kit.Ghost}}
		closed := design.Group{ID: "done", Title: "Done", Folded: slices.Contains(folded.Get(t), "done"),
			More: &widgets.Action{ID: "more", Label: kit.Lit("Show 20 more"), Variant: kit.Ghost}}
		for _, row := range todoRows(done, t) {
			if row.Tick.Done {
				closed.Rows = append(closed.Rows, row)
			} else {
				open.Rows = append(open.Rows, row)
			}
		}
		open.Count, closed.Count = len(open.Rows), len(closed.Rows)
		return []design.Group{open, closed}
	}
	return show(ctx, design.Rows(ctx, design.RowsOpts{Label: kit.Lit("To-do"), Groups: groups,
		OnFold: func(id string, want bool) { folded.Set(without(folded.Peek(), id, want)) }}))
}
