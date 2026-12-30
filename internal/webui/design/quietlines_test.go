// SPDX-License-Identifier: MIT

package design

import (
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// A page has one main button. A button of a line without a look of its own was one on every line.
func TestSeveralLinesHaveNoMainButton(t *testing.T) {
	line := func(id string) Row {
		return Row{ID: id, Actions: []widgets.Action{{ID: "delete"}, {ID: "more", Variant: kit.Ghost}}}
	}
	looks := func(rows []Row) (out []kit.Variant) {
		for _, row := range rows {
			for _, action := range row.Actions {
				out = append(out, action.Variant)
			}
		}
		return out
	}
	given := []Row{line("a"), line("b")}
	many := quietLines(RowsOpts{Rows: rx.Const(given)}).Rows(rx.Untracked())
	for i, want := range []kit.Variant{kit.Outline, kit.Ghost, kit.Outline, kit.Ghost} {
		if looks(many)[i] != want {
			t.Errorf("button %d of several lines looks like %v, want %v", i, looks(many)[i], want)
		}
	}
	if given[0].Actions[0].Variant != kit.Primary {
		t.Error("the rows of the page were changed")
	}
	if one := quietLines(RowsOpts{Rows: rx.Const(given[:1])}).Rows(rx.Untracked()); looks(one)[0] != kit.Primary {
		t.Error("the only line lost its main button")
	}
	groups := quietLines(RowsOpts{Groups: rx.Const([]Group{{ID: "x", Rows: given[:1]}, {ID: "y", Rows: []Row{{ID: "parent", Rows: given[1:]}}}})}).Groups(rx.Untracked())
	if looks(groups[0].Rows)[0] != kit.Outline || looks(groups[1].Rows[0].Rows)[0] != kit.Outline {
		t.Error("lines of several groups have a main button")
	}
}
