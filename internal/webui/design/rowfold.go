// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// hidesRows reports that the rows below a row are out of sight. Without OnFold nobody could bring
// them back.
func hidesRows(o RowsOpts, r Row) bool { return r.Folded && o.OnFold != nil }

// flatten returns rows with the ones below them, in the order of the list. With all it includes
// those that are folded away.
func flatten(o RowsOpts, rows []Row, all bool) []Row {
	var out []Row
	for _, row := range rows {
		out = append(out, row)
		if all || !hidesRows(o, row) {
			out = append(out, flatten(o, row.Rows, all)...)
		}
	}
	return out
}

// rowsBelow are the rows inside a row, as a list of their own.
func rowsBelow(o RowsOpts, item rx.Read[rowEntry]) h.Node {
	return h.If(func(t *rx.Track) bool { r := item.Get(t).row; return len(r.Rows) > 0 && !hidesRows(o, r) }, func(ctx context.Context) h.Node {
		entries := memoEntries(ctx, func(t *rx.Track) []rowEntry {
			cur := item.Get(t)
			return wrapEntries(cur.row.Rows, cur.rev)
		}).Get
		full := func(t *rx.Track) int { return len(item.Get(t).row.Rows) }
		return h.Ul(rowsStyle.Sheet(), rowsBelowStyle.Sheet(), h.BindAttr("aria-label", func(t *rx.Track) string { return item.Get(t).row.Title }),
			rowItems(ctx, o, entries, full))
	})
}

// rowArrow opens and closes the rows below a row. A row without any keeps the place free.
func rowArrow(ctx context.Context, o RowsOpts, item rx.Read[Row]) h.Node {
	if len(item.Peek().Rows) == 0 {
		return h.Div(tickStyle.Sheet(), rowArrowSpace.Sheet(), onScreen())
	}
	return h.Div(tickStyle.Sheet(), onScreen(), Button(ctx, kit.ButtonOpts{
		Common: kit.Common{Size: kit.SizeSm, AriaLabel: rowLabelText(item, func(r Row) string { return r.FoldLabel }), Attrs: []h.Item{
			rowArrowStyle.Sheet(), h.Data(controlKey, "fold"),
			h.BindAttr("aria-expanded", func(t *rx.Track) string { return strconv.FormatBool(!item.Get(t).Folded) }),
		}},
		IconOnly: true, Leading: IconChevron.Draw, Variant: kit.Ghost,
		OnClick: func() { o.OnFold(item.Peek().ID, !item.Peek().Folded) },
	}))
}

func rowLabelText(item rx.Read[Row], pick func(Row) string) kit.Text {
	return kit.Fn(func(t *rx.Track) string { return pick(item.Get(t)) })
}

// arrowKeys folds with Left and opens with Right, from the title.
func arrowKeys(folded func() bool, fold func(bool)) h.Item {
	return h.OnKeyDown(func(e h.Event) {
		want, ok := map[string]bool{"ArrowLeft": true, "ArrowRight": false}[e.Key()]
		if ok && !e.CtrlKey() && !e.MetaKey() && !e.AltKey() && !e.ShiftKey() && folded() != want {
			fold(want)
		}
	})
}
