// SPDX-License-Identifier: MIT

package specimen

import (
	"context"
	"errors"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func selectionParts() []part {
	return []part{
		{"selecting", "Selecting several", func(ctx context.Context, _ *router.Context) h.Node { return selectingView(ctx, "rent") }},
		{"selecting-none", "Selecting, before it starts", func(ctx context.Context, _ *router.Context) h.Node { return selectingView(ctx) }},
	}
}

func selectingView(ctx context.Context, chosen ...string) h.Node {
	done := rx.NewEqual([]string{"filters"}, same)
	gone := rx.NewEqual([]string(nil), same)
	groups := func(t *rx.Track) []design.Group {
		rows := slices.DeleteFunc(todoRows(done, t), func(r design.Row) bool { return slices.Contains(gone.Get(t), r.ID) })
		late := min(2, len(rows))
		return []design.Group{
			{ID: "late", Title: "Late", Count: late, Rows: rows[:late]},
			{ID: "accounts", Title: "Money", Total: usd(1124556098), Rows: accountRows()},
		}
	}
	selection := design.NewSelection(ctx, func(t *rx.Track) []string {
		var ids []string
		for _, group := range groups(t) {
			for _, row := range group.Rows {
				ids = append(ids, row.ID)
			}
		}
		return ids
	})
	if len(chosen) > 0 {
		selection.Signal().Set(chosen)
	}
	remove := func(ids []string) error { gone.Set(append(slices.Clone(gone.Peek()), ids...)); return nil }
	refuse := func([]string) error { return errors.New("Somebody else changed this. Look at it again.") }
	return show(ctx, h.Div(selection.Button(ctx)),
		design.Rows(ctx, design.RowsOpts{Label: kit.Lit("To-do"), Groups: groups, Selection: selection, OnFold: func(string, bool) {}}),
		design.SelectionBar(ctx, selection, []design.BulkAction{
			{ID: "done", Label: kit.Lit("Mark as done"), Run: remove},
			{ID: "move", Label: kit.Lit("Move to"), Choices: []design.BulkChoice{{ID: "today", Label: kit.Lit("Today"), Run: refuse}, {ID: "week", Label: kit.Lit("One week later"), Run: refuse}}},
			{ID: "for", Label: kit.Lit("For"), Choices: []design.BulkChoice{{ID: "nobody", Label: kit.Lit("Nobody in particular"), Run: refuse}, {ID: "maria", Label: kit.Lit("Maria"), Run: refuse}}},
			{ID: "delete", Label: kit.Lit("Delete"), Run: remove},
		}))
}
