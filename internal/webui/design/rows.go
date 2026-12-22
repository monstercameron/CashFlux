// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"reflect"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Row is one record in a list, already worded.
type Row struct {
	ID string
	// Title names the record. Href makes it a link, usually "?open=<id>", which keeps the rest of
	// the address.
	Title string
	Href  string
	// Tick is a checkbox at the left, for things that get done.
	Tick *Tick
	// Detail is one quiet sentence. Facts are short facts side by side, used instead of a sentence
	// joined with commas. Note is a last line of its own.
	Detail   string
	Facts    []Fact
	Note     string
	NoteTone Tone
	// Total is the amount at the right edge. Reading is words there instead, such as "$38 over".
	Total   *kernel.Total
	Reading string
	Tone    Tone
	Signed  bool
	Meter   *Meter
	// Actions are shown at the end of the row, or below it on a phone. Two at most; the rest go in
	// Menu, behind one button, or in the record's drawer.
	Actions []widgets.Action
	Menu    []widgets.MenuEntry
	OnMenu  func(id string)
}

// Fact is a short fact about a record, such as "Every month".
type Fact struct {
	Text string
	Tone Tone
}

// Tick is a checkbox for a record that gets done. Label says what a press does, such as "Mark Pay
// the rent as done". The box shows Done, so it changes when the data does and not before.
type Tick struct {
	Done  bool
	Label string
	Set   func(done bool)
}

// RowsOpts parameterises Rows.
type RowsOpts struct {
	// Label names the list for screen readers. Title is a visible heading; leave it out when the
	// page has only this list.
	Label kit.Text
	Title kit.Text
	// Total is the sum of the list, beside its title.
	Total rx.Getter[*kernel.Total]
	Rows  rx.Getter[[]Row]
	// Plain leaves out the panel around the list, for one inside a tile or a drawer.
	Plain bool
}

// Rows is a list of records: the evidence of a register page. When a record changes only the
// changed texts are redrawn, so the keyboard focus stays where it is.
func Rows(ctx context.Context, o RowsOpts) h.Node {
	id := a11y.UseID(ctx, "rows")
	if o.Plain {
		return list(ctx, o, id)
	}
	common := kit.Common{ID: id}
	if !o.Title.Zero() {
		common.Attrs = []h.Item{h.Aria("labelledby", id+"-title")}
	}
	return widgets.Panel(ctx, widgets.PanelOpts{
		Common: common, Padding: widgets.PaddingNone,
		Body: func(ctx context.Context) h.Node { return list(ctx, o, id) },
	})
}

func list(ctx context.Context, o RowsOpts, id string) h.Node {
	plain := h.Data("plain", strconv.FormatBool(o.Plain))
	grid := []h.Item{gridStyle.Sheet()}
	if !o.Title.Zero() {
		grid = append(grid, h.Div(listHeadStyle.Sheet(), plain, listHead(ctx, o, id+"-title", plain)))
	}
	grid = append(grid, h.Ul(rowsStyle.Sheet(), o.Label.Attr(ctx, "aria-label"), rowItems(o.Rows)))
	return h.Div(listStyle.Sheet(), plain, h.Div(grid...))
}

// listHead is the title of a list with its sum. It is drawn here and not by the panel, which has no
// place for an amount.
func listHead(ctx context.Context, o RowsOpts, id string, plain h.Item) h.Node {
	level := h.H2
	if o.Plain {
		level = h.H3
	}
	title := level(listTitle.Sheet(), plain, h.ID(id), o.Title.Node(ctx))
	if o.Total == nil {
		return title
	}
	return h.Fragment(title, h.Key(func(t *rx.Track) string { return totalKey(o.Total(t)) }, func(ctx context.Context, _ string) h.Node {
		return headTotal(ctx, o.Total(rx.Untracked()))
	}))
}

// headTotal is an amount in a heading, with a line that says which currencies it leaves out.
func headTotal(ctx context.Context, total *kernel.Total) h.Node {
	if total == nil {
		return h.Fragment()
	}
	amount := h.Div(rowEndStyle.Sheet(), Amount(ctx, AmountOpts{Value: total.Amount}))
	if len(total.Missing) == 0 {
		return amount
	}
	return h.Fragment(amount, h.Span(factStyle.Sheet(), headNoteStyle.Sheet(), h.T(missingText(ctx, total))))
}

// totalKey tells totals apart that look different.
func totalKey(total *kernel.Total) string {
	if total == nil {
		return ""
	}
	return fullAmount(total.Amount) + " " + strings.Join(total.Missing, " ")
}

func rowItems(rows rx.Getter[[]Row]) h.Node {
	return h.ForSlice(rows, func(r Row) string { return r.ID }, sameRow,
		func(_ context.Context, item rx.Read[Row], index rx.Read[int]) h.Node {
			first := func(t *rx.Track) string { return strconv.FormatBool(index.Get(t) == 0) }
			return h.Li(rowStyle.Sheet(), h.Data("row", item.Peek().ID), h.BindAttr("data-first", first),
				// Parts that come or go redraw the row; new texts do not.
				h.Key(func(t *rx.Track) string { return shapeOf(item.Get(t)) }, func(ctx context.Context, _ string) h.Node {
					return drawRow(ctx, item)
				}))
		})
}

// sameRow keeps a row that did not change as it is. Functions never compare as equal, so a row with
// buttons always counts as changed, and its buttons use the newest data.
func sameRow(a, b Row) bool { return reflect.DeepEqual(a, b) }
