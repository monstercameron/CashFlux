// SPDX-License-Identifier: MIT

package design

import (
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// quietLines takes the look of the main button from the lines of a list with several of them: "Delete" on every line
// was louder than what the page is for. A single line may have it, for one suggestion is what a drawer is about.
func quietLines(o RowsOpts) RowsOpts {
	if rows := o.Rows; rows != nil {
		o.Rows = func(t *rx.Track) []Row {
			now := rows(t)
			return quieted(now, countRows(now) > 1)
		}
	}
	if groups := o.Groups; groups != nil {
		o.Groups = func(t *rx.Track) []Group {
			now, count := groups(t), 0
			for _, group := range now {
				count += countRows(group.Rows)
			}
			out := now
			for i, group := range now {
				if !loud(group.Rows, count > 1) {
					continue
				}
				if &out[0] == &now[0] {
					out = slices.Clone(now)
				}
				out[i].Rows = quieted(group.Rows, true)
			}
			return out
		}
	}
	return o
}

func countRows(rows []Row) int {
	count := len(rows)
	for _, row := range rows {
		count += countRows(row.Rows)
	}
	return count
}

// loud reports whether a line of several has a main button.
func loud(rows []Row, several bool) bool {
	return several && slices.ContainsFunc(rows, func(row Row) bool {
		return slices.ContainsFunc(row.Actions, isMain) || loud(row.Rows, true)
	})
}

func isMain(action widgets.Action) bool { return action.Variant == kit.Primary }

// quieted gives the main buttons of the lines a frame instead. What the page handed over stays as it is.
func quieted(rows []Row, several bool) []Row {
	if !loud(rows, several) {
		return rows
	}
	out := slices.Clone(rows)
	for i, row := range out {
		out[i].Rows = quieted(row.Rows, true)
		if !slices.ContainsFunc(row.Actions, isMain) {
			continue
		}
		out[i].Actions = slices.Clone(row.Actions)
		for j := range out[i].Actions {
			if isMain(out[i].Actions[j]) {
				out[i].Actions[j].Variant = kit.Outline
			}
		}
	}
	return out
}
