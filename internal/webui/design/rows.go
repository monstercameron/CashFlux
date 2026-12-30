// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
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
	// Sign is the glyph of a category, by its name, right before the title. See CategorySign.
	Sign string
	// Picture stands before the title. For titles that line up give one to every row of the list, those
	// without a file only its Icon. A tick, an arrow or the box for selecting takes its place.
	Picture *RowPicture
	// Rows are records below this one, such as its subcategories. Folded hides them, when
	// RowsOpts.OnFold lets people fold; FoldLabel says what the arrow before the title does.
	Rows      []Row
	Folded    bool
	FoldLabel string
	// Part is the part of the page's picture the record belongs to, such as its day in a calendar.
	// Several rows may have the same one. See RowsOpts.Pointed.
	Part string
	// Detail is one quiet sentence. Facts are short facts side by side, used instead of a sentence
	// joined with commas. Note is a last line of its own.
	Detail   string
	Facts    []Fact
	Note     string
	NoteTone Tone
	// Brief is for a journal, whose rows are read one after the other: the detail follows the title,
	// and the facts stand at the right edge. That is one line in a wide list, and two in a narrow one
	// with the facts and the buttons on the second. Leave out Total, Reading and Course,
	// which have that place.
	Brief bool
	// Total is the amount at the right edge. Reading is words there instead, such as "$38 over".
	Total   *kernel.Total
	Reading string
	// BriefReading says that Reading is one short word, such as "Open". It stays beside the title in a narrow list.
	BriefReading bool
	Tone         Tone
	Signed       bool
	Meter        *Meter
	// Shares are a bar in the place of the meter, for a record without a target: how much of the
	// whole it is, and of which parts.
	Shares []Share
	// Course is a small line of the last months, without words. The last day is today. A meter or
	// shares take its place. It is hidden from screen readers, so the record's drawer has to say
	// the same.
	Course []DayAmount
	// Actions are shown at the end of the row, or below it on a phone. Two at most; the rest go in
	// Menu, behind one button, or in the record's drawer. ActionLabels optionally gives each action a
	// record-specific aria-label, indexed to match Actions.
	Actions      []widgets.Action
	ActionLabels []kit.Text
	Menu         []widgets.MenuEntry
	MenuLabel    kit.Text
	Switch       *Switch
	OnMenu       func(id string)
	// compact keeps the buttons beside the title on a phone too. Those with an icon show only that.
	compact bool
}

// Fact is a short fact about a record, such as "Every month".
type Fact struct {
	Text string
	// Sign is the glyph of a category before Text, by its name. See CategorySign.
	Sign string
	Tone Tone
	// Href makes the fact a link in a RecordTable, to change it there and then, and Label is what a screen
	// reader calls it, beginning with Text. The Tab key passes it by, so the menu of the row has to lead
	// to the same place.
	Href, Label string
	// Paper is plain text shown only when printed in a RecordTable cell whose button is hidden on paper.
	Paper string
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
	// MissingSaid says that the page tells elsewhere why a sum leaves out a currency, so that the sums of the
	// headings only name it: "Without CHF".
	MissingSaid rx.Getter[bool]
	Rows        rx.Getter[[]Row]
	// Groups are used instead of Rows when the list has parts. OnFold lets people fold them; the
	// page keeps which ones are. It gets the id of a row when that has rows of its own. Nil:
	// nothing folds.
	Groups rx.Getter[[]Group]
	OnFold func(id string, folded bool)
	// Selection lets people choose several rows. Nil: rows cannot be selected.
	Selection *Selection
	// Keys are letters that do something to the record whose title has the focus.
	Keys map[string]func(id string)
	// Limit is how many rows the list and each group show at first. A button under them says how
	// many more there are, "Show 3 more", and opens them. Pass all rows: the list leaves out and counts.
	// 0 shows all, and so does a list with a single row too many.
	Limit int
	// MoreText words that button, such as "Show 3 more late payments". group is the id of the group, or
	// "" in a list without groups. An empty text is "Show 3 more".
	MoreText func(group string, count int) string
	// Pointed is the part of the page's picture that is pointed at, or "". The list sets it while the
	// pointer or the focus is on a row, and rows of that part stand out quietly. Give the picture
	// the same signal.
	Pointed *rx.Signal[string]
	// Abreast is for a long list to look things up in, such as payments. In a wide list the facts of a
	// row stand beside its title, each in a column of its own, and the amounts at the edge, so that a
	// record takes one line and people compare down the columns. All rows have the same facts in the
	// same order then, five at most. The columns are as wide as their words, and the titles get the
	// rest. One without Text keeps its column: the buttons of the row stand in the first of these, and
	// where all are empty and there are no buttons, the title runs across them. A narrow list leaves
	// them out.
	Abreast bool
	// Plain leaves out the panel around the list, for one inside a tile or a drawer.
	Plain bool

	// focus keeps the focus in the list, see newFocusKeeper. The list sets it.
	focus *focusKeeper
	// titleID is the id of the visible heading, or "". The list sets it.
	titleID string
}

// Rows is a list of records: the evidence of a register page. When a record changes only the
// changed texts are redrawn, so the keyboard focus stays where it is. The arrow keys walk from title
// to title, and when a row goes away its neighbour takes the focus.
func Rows(ctx context.Context, o RowsOpts) h.Node {
	id := a11y.UseID(ctx, "rows")
	if o.Plain {
		return list(ctx, o, id)
	}
	common := kit.Common{ID: id}
	if !o.Title.Zero() {
		common.Attrs = []h.Item{h.Aria("labelledby", id+"-title")}
	}
	return Panel(ctx, widgets.PanelOpts{
		Common: common, Padding: widgets.PaddingNone,
		Body: func(ctx context.Context) h.Node { return list(ctx, o, id) },
	})
}

func list(ctx context.Context, o RowsOpts, id string) h.Node {
	o = quietLines(o)
	plain := h.Data("plain", strconv.FormatBool(o.Plain))
	o.focus = newFocusKeeper(ctx, o.Selection, o.Keys)
	if !o.Title.Zero() {
		o.titleID = id + "-title"
	}
	limit := newRowLimit(ctx, o)
	o.focus.onMore = limit.mount.expandAll
	grid := []h.Item{gridStyle.Sheet(), h.Data("abreast", strconv.FormatBool(o.Abreast)), h.Data("titled", strconv.FormatBool(!o.Title.Zero() && !o.Plain)), h.Ref(limit.list)}
	if !o.Title.Zero() {
		grid = append(grid, h.Div(listHeadStyle.Sheet(), plain, listHead(ctx, o, o.titleID, plain)))
	}
	if o.Groups != nil {
		grid = append(grid, groupItems(limit), limit.mount.groupsSpacer(o))
	} else {
		entries := limit.mount.flat.Get
		full := func(t *rx.Track) int { return len(limit.mount.rows(t)) }
		grid = append(grid, h.Ul(rowsStyle.Sheet(), h.Data("row-list", ""), Glide(ctx, entryIDs(entries)), o.Label.Attr(ctx, "aria-label"), rowItems(ctx, o, entries, full)),
			limit.mount.pendingSpacer(o, limit.mount.flatPending),
			limit.button("", limit.mount.rows))
	}
	menus := func(t *rx.Track) string { return strconv.FormatBool(hasMenus(limit, t)) }
	root := []h.Item{listStyle.Sheet(), layered(), plain, h.BindAttr("data-menus", menus), o.pointing(), o.focus.keep(ctx, places(limit)), limit.mount.listeners(), h.Div(grid...)}
	if o.Selection != nil {
		root = append(root, o.Selection.watchShift())
	}
	return h.Div(root...)
}

// hasMenus reports that a row of the list has a menu, so that the menus have a column.
func hasMenus(limit *rowLimit, t *rx.Track) bool {
	if limit.Groups == nil {
		return anyMenu(limit.mount.rows(t))
	}
	return slices.ContainsFunc(limit.mount.groups(t), func(g Group) bool { return anyMenu(g.Rows) })
}

func anyMenu(rows []Row) bool {
	return slices.ContainsFunc(rows, func(r Row) bool { return len(r.Menu) > 0 || anyMenu(r.Rows) })
}

// places are the rows and headings a list shows, from top to bottom.
func places(o *rowLimit) rx.Getter[[]place] {
	return func(t *rx.Track) []place {
		if o.Groups == nil {
			entries := o.mount.flat.Get(t)
			out := make([]place, 0, len(entries))
			for _, e := range entries {
				out = appendRowPlaces(out, o.RowsOpts, "", e.row)
			}
			return out
		}
		plan := o.mount.plan.Get(t)
		capped, budget := o.mount.capped(t), 0
		if capped {
			budget = o.mount.budget.Get(t)
		}
		out := make([]place, 0, len(plan.list)+plan.total)
		for _, g := range plan.list[:o.mount.reached.Get(t)] {
			out = append(out, place{group: g.id})
			if g.folded || len(g.rows) == 0 {
				continue
			}
			rows := g.rows
			if capped {
				avail := budget - g.offset
				if avail <= 0 {
					continue
				}
				if avail < len(rows) {
					rows = rows[:avail]
				}
			}
			for _, row := range rows {
				out = appendRowPlaces(out, o.RowsOpts, g.id, row)
			}
		}
		return out
	}
}

func appendRowPlaces(out []place, o RowsOpts, group string, row Row) []place {
	out = append(out, place{group: group, row: row.ID})
	if len(row.Rows) > 0 && !hidesRows(o, row) {
		for _, child := range row.Rows {
			out = appendRowPlaces(out, o, group, child)
		}
	}
	return out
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
	return h.Fragment(title, headTotal(o, o.Total, rx.Const(""), rx.Const(Plain), rx.Const(false)))
}

// headTotal is the amount of a heading, and under the heading its note and which currencies the
// amount leaves out.
func headTotal(o RowsOpts, total rx.Getter[*kernel.Total], note rx.Getter[string], tone rx.Getter[Tone], signed rx.Getter[bool]) h.Node {
	return h.Key(func(t *rx.Track) string { return totalKey(total(t), tone(t), signed(t)) }, func(ctx context.Context, _ string) h.Node {
		lines := []h.Item{headLines.Sheet(), h.Data("lines", ""), h.If(func(t *rx.Track) bool { return note(t) != "" }, func(context.Context) h.Node {
			return h.Span(factStyle.Sheet(), h.Text(note))
		})}
		now := total(rx.Untracked())
		if now == nil {
			return h.Div(lines...)
		}
		if len(now.Missing) > 0 {
			language := Tongue(ctx)
			lines = append(lines, h.Span(factStyle.Sheet(), h.Text(func(t *rx.Track) string {
				language(t)
				if o.MissingSaid != nil && o.MissingSaid(t) {
					return i18n.T(ctx, "web.rows.without", i18n.Str("currencies", Listed(ctx, now.Missing)))
				}
				return missingText(ctx, now)
			})))
		}
		return h.Fragment(h.Div(rowEndStyle.Sheet(), Amount(ctx, AmountOpts{Value: now.Amount, Tone: tone(rx.Untracked()), Signed: signed(rx.Untracked())})), h.Div(lines...))
	})
}

// totalKey tells totals apart that look different.
func totalKey(total *kernel.Total, tone Tone, signed bool) string {
	if total == nil {
		return ""
	}
	return FullAmount(total.Amount) + " " + string(tone) + " " + strconv.FormatBool(signed) + " " + strings.Join(total.Missing, " ")
}

// rowItems draws rows. entries is read by several of its parts, so it has to be a memo or as cheap.
func rowItems(ctx context.Context, o RowsOpts, entries rx.Getter[[]rowEntry], full rx.Getter[int]) h.Node {
	tree := rx.Const(false)
	if o.OnFold != nil { // every row asks whether one of them has rows of its own
		tree = rx.NewMemo(ctx, func(t *rx.Track) bool {
			return slices.ContainsFunc(entries(t), func(e rowEntry) bool { return len(e.row.Rows) > 0 })
		}).Get
	}
	return h.ForSlice(entries, func(e rowEntry) string { return e.row.ID }, sameRowEntry,
		func(rowCtx context.Context, raw rx.Read[rowEntry], index rx.Read[int]) h.Node {
			item := entryRead{raw}
			first := func(t *rx.Track) string { return strconv.FormatBool(index.Get(t) == 0) }
			figure := func(t *rx.Track) string { return strconv.FormatBool(item.Get(t).figureMoves()) }
			words := func(t *rx.Track) string { return strconv.FormatBool(item.Get(t).Reading != "") }
			setSize := func(t *rx.Track) string { return strconv.Itoa(full(t)) }
			posInSet := func(t *rx.Track) string { return strconv.Itoa(index.Get(t) + 1) }
			menu := holdShape(func(t *rx.Track) string { return shapeOf(item.Get(t)) })
			return h.Li(rowStyle.Sheet(), layered(), h.Data("row", item.Peek().ID), h.Data("brief", strconv.FormatBool(item.Peek().Brief)), h.BindAttr("data-first", first), h.BindAttr("data-figure", figure), h.BindAttr("data-words", words),
				h.BindAttr("aria-setsize", setSize), h.BindAttr("aria-posinset", posInSet),
				o.Selection.mark(item.Peek().ID), o.pointedAt(item),
				// Parts that come or go redraw the row; new texts do not.
				h.Key(menu.get, func(ctx context.Context, _ string) h.Node {
					return drawRow(ctx, o, item, tree, o.focus.opens(rowCtx, menu.open))
				}), Pencilled(rowCtx, item.Peek().ID), rowsBelow(o, raw))
		})
}

// sameRow keeps a row that did not change as it is. Functions never compare as equal, so a row with
// buttons always counts as changed, and its buttons use the newest data.
func sameRow(a, b Row) bool { return reflect.DeepEqual(a, b) }
