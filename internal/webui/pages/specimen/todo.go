// SPDX-License-Identifier: MIT

package specimen

import (
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// todoRows are to-dos; done holds the ids of the ones that are ticked.
func todoRows(done *rx.Signal[[]string], t *rx.Track) []design.Row {
	rows := []design.Row{
		{ID: "rent", Title: "Pay the rent", Facts: []design.Fact{{Text: "Was due Friday", Tone: design.Bad}, {Text: "Important", Tone: design.Watch}, {Text: "Every month"}, {Text: "For Maria"}}},
		{ID: "insurance", Title: "Compare the car insurance with at least three other companies before it renews", Facts: []design.Fact{{Text: "Due Dec 31"}, {Text: "1 of 5 steps done"}, {Text: "About Everyday Checking"}}},
		{ID: "filters", Title: "Buy water filters"},
	}
	for i := range rows {
		id := rows[i].ID
		ticked := slices.Contains(done.Get(t), id)
		rows[i].Href = "?open=" + id
		rows[i].Tick = &design.Tick{Done: ticked, Label: "Mark " + rows[i].Title + " as done", Set: func(want bool) {
			ids := slices.DeleteFunc(slices.Clone(done.Peek()), func(s string) bool { return s == id })
			if want {
				ids = append(ids, id)
			}
			done.Set(ids)
		}}
		rows[i].Menu = []widgets.MenuEntry{
			{Label: kit.Lit("Move to"), Heading: true}, entry("today", "Today"), entry("tomorrow", "Tomorrow"),
			{Separator: true}, entry("edit", "Edit"), {ID: "delete", Label: kit.Lit("Delete"), Tone: widgets.ToneDanger},
		}
	}
	return rows
}
