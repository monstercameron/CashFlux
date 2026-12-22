// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"reflect"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Row is one record in a Rows list, already worded.
type Row struct {
	ID string
	// Title names the record. Detail and Note are the two quieter lines under it.
	Title, Detail, Note string
	// Total is the amount at the right edge. Nil shows none.
	Total  *kernel.Total
	Tone   Tone
	Signed bool
	// Actions are shown at the end of the row, or below it on a phone. Two at most; the rest
	// belong in the record's drawer.
	Actions []widgets.Action
}

// RowsOpts parameterises Rows.
type RowsOpts struct {
	// Label names the list for screen readers. Title is a visible heading; leave it out when the
	// page has only this list.
	Label kit.Text
	Title kit.Text
	Rows  rx.Getter[[]Row]
}

var rowsStyle = ds.Lazy{Build: func() css.Sheet {
	// The last divider lies on the border of the panel: monstercameron/GoWebFrameWidgets#196.
	return css.Style(css.Decls("margin: 0; margin-block-end: calc(-1 * var(--fw-border-width)); padding: 0; list-style: none; overflow: hidden; border-end-start-radius: var(--fw-radius-md); border-end-end-radius: var(--fw-radius-md)"))
}}

// Rows is a list of records in a panel: the evidence of a register page. When a record changes
// only the changed texts are redrawn, so the keyboard focus stays where it is.
func Rows(ctx context.Context, o RowsOpts) h.Node {
	return widgets.Panel(ctx, widgets.PanelOpts{
		Title: o.Title, HeadingLevel: 2, Padding: widgets.PaddingNone,
		Body: func(ctx context.Context) h.Node {
			return h.Ul(rowsStyle.Sheet(), o.Label.Attr(ctx, "aria-label"),
				h.ForSlice(o.Rows, func(r Row) string { return r.ID }, sameRow,
					func(ctx context.Context, item rx.Read[Row], _ rx.Read[int]) h.Node {
						// Parts that come or go redraw the row; new texts do not.
						return h.Li(h.Key(func(t *rx.Track) string { return shapeOf(item.Get(t)) }, func(ctx context.Context, _ string) h.Node {
							return row(ctx, item)
						}))
					}))
		},
	})
}

func row(ctx context.Context, item rx.Read[Row]) h.Node {
	text := func(pick func(Row) string) kit.Text {
		if pick(item.Peek()) == "" {
			return kit.Text{}
		}
		return kit.Fn(func(t *rx.Track) string { return pick(item.Get(t)) })
	}
	first := item.Peek()
	actions := slices.Clone(first.Actions)
	for i, action := range actions {
		if action.OnClick != nil {
			actions[i].OnClick = func() { item.Peek().Actions[i].OnClick() }
		}
	}
	o := widgets.RecordRowOpts{
		Title: text(func(r Row) string { return r.Title }), Description: text(func(r Row) string { return r.Detail }),
		Metadata: text(func(r Row) string { return r.Note }), Variant: widgets.RecordRowDivided,
		ActionsLabel: kit.Msg("web.row.actions", i18n.Str("name", first.Title)), Actions: actions,
	}
	if first.Total != nil {
		o.Trailing = func(ctx context.Context) h.Node { return rowTotal(item) }
	}
	return widgets.RecordRow(ctx, o)
}

func rowTotal(item rx.Read[Row]) h.Node {
	return h.Key(func(t *rx.Track) string {
		r := item.Get(t)
		return strings.Join(append([]string{fullAmount(r.Total.Amount), string(r.Tone)}, r.Total.Missing...), " ")
	}, func(ctx context.Context, _ string) h.Node {
		r := item.Peek()
		return Total(ctx, *r.Total, AmountOpts{Tone: r.Tone, Signed: r.Signed})
	})
}

// shapeOf says which parts a row has.
func shapeOf(r Row) string {
	var shape strings.Builder
	for _, has := range []bool{r.Detail != "", r.Note != "", r.Total != nil} {
		if has {
			shape.WriteByte('1')
		} else {
			shape.WriteByte('0')
		}
	}
	for _, action := range r.Actions {
		shape.WriteString(" " + action.ID + " " + action.Href)
	}
	return shape.String()
}

func sameRow(a, b Row) bool {
	if !slices.EqualFunc(a.Actions, b.Actions, func(x, y widgets.Action) bool { return x.ID == y.ID && x.Href == y.Href }) {
		return false
	}
	// Functions never compare as equal, so a row with buttons always counts as changed: its
	// buttons then use the newest data.
	return reflect.DeepEqual(a, b)
}
