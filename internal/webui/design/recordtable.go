// SPDX-License-Identifier: MIT

package design

import (
	"cmp"
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// RecordPart is what a column of a RecordTable shows of its rows.
type RecordPart int

const (
	// FactPart is the fact of the row in the place of Fact.
	FactPart RecordPart = iota
	// NamePart is the title, with the detail and the note under it.
	NamePart
	// FigurePart is the amount or the reading.
	FigurePart
)

// RecordColumn is one column of a RecordTable.
type RecordColumn struct {
	// ID is what OnSort gets.
	ID    string
	Title kit.Text
	Part  RecordPart
	Fact  int
	// Sorts makes the heading a button.
	Sorts bool
	// Buttons puts the buttons of a row here when its fact is empty, such as a button to choose the
	// category that is missing. Elsewhere they stand under the name.
	Buttons bool
	// Numeric lines figures up at the right edge.
	Numeric bool
	// Short says that its facts are never long, such as days. They stay on one line in a wide table.
	Short bool
}

// RecordTableOpts parameterises RecordTable.
type RecordTableOpts struct {
	// Label names the table for screen readers.
	Label kit.Text
	// Rows come in the order to show them in.
	Rows rx.Getter[[]Row]
	// Columns stay the same as long as the table is there. The first one also names the row for the box
	// that chooses it.
	Columns []RecordColumn
	// Menus says that rows have a menu, which gets a column of its own at the end.
	Menus bool
	// Selection shows a box in every row. Nil: rows cannot be selected.
	Selection *Selection
	Keys      map[string]func(id string)
	// Pointed is the part of the page's picture that is pointed at, as in RowsOpts.
	Pointed *rx.Signal[string]
	// Plain leaves out the frame and background, keeps headings quiet and not sticky, disables sorting,
	// and uses compact spacing, for a table inside a drawer or tile.
	Plain bool
	// Sort is the column the rows are sorted by, and OnSort is a press on a heading. The first press
	// sorts from the smallest, the second from the largest, and the third asks for the usual order with
	// an empty column.
	Sort   rx.Getter[widgets.TableSortState]
	OnSort func(column string, down bool)
}

// ReviewTableMinWidth is the frame width (54rem) at which a Review table fits all of its columns
// and whole payee names without horizontal scrolling. Measured in Chromium across English and
// Spanish: 836px breaks payee names while 856px fits cleanly; at 1024px with the menu closed the
// frame is 888px.
const ReviewTableMinWidth = 54 * 16

// RecordTable shows the same records as Rows in a table with headings, for a wide list that people
// look things up in and sort. Below ds.AtLG use Rows. The arrow keys walk from title to title, and Space
// chooses, as in Rows.
func RecordTable(ctx context.Context, o RecordTableOpts) h.Node {
	table := &recordTable{
		RecordTableOpts: o,
		rows:            rx.NewKeyedListEqual(nil, func(r Row) string { return r.ID }, sameRow),
		// The ids are a list of their own, so that a change in a row redraws only what is different.
		ids:   rx.NewKeyedList(nil, func(id string) string { return id }),
		focus: newFocusKeeper(ctx, o.Selection, o.Keys),
	}
	rx.WatchSync(ctx, func(t *rx.Track) {
		rows := o.Rows(t)
		ids := make([]string, len(rows))
		for i, row := range rows {
			ids[i] = row.ID
		}
		rx.Batch(ctx, func() { table.rows.SetAll(rows); table.ids.SetAll(ids) })
	})
	root := []h.Item{tableFrame.Sheet(), layered(), h.Data(recordsKey, ""), h.Data("plain", boolText(o.Plain)), h.Data("has-menu", boolText(o.Menus)), RowsOpts{Pointed: o.Pointed}.pointing(), table.focus.keep(ctx, table.places)}
	if o.Selection != nil {
		root = append(root, o.Selection.watchShift())
	}
	return h.Div(append(root, h.Div(tableRoom.Sheet(), table.draw(ctx)))...)
}

type recordTable struct {
	RecordTableOpts
	rows  *rx.KeyedList[string, Row]
	ids   *rx.KeyedList[string, string]
	focus *focusKeeper
}

func (r *recordTable) draw(ctx context.Context) h.Node {
	same := func(id string) string { return id }
	opts := widgets.TableOpts[string]{
		Common: kit.Common{AriaLabel: r.Label}, Source: widgets.KeyedTableRows(r.ids, same, same), Key: same, Columns: r.columns(ctx),
		Dense: r.Plain,
	}
	if r.Selection != nil {
		opts.Selection, opts.Selected, opts.OnSelect = widgets.SelectMultiple, r.boxes(ctx), r.Selection.ticked
	}
	if r.Sort != nil && !r.Plain {
		opts.Sort, opts.OnSort = rx.New(r.Sort(rx.Untracked())), r.OnSort
		rx.WatchSync(ctx, func(t *rx.Track) { opts.Sort.Set(r.Sort(t)) })
	}
	return widgets.Table(ctx, opts)
}

// boxes are the ticked boxes. The table takes the tick from a row that leaves it, but a record that is only
// further down after sorting is still chosen, so the ticks are a copy.
func (r *recordTable) boxes(ctx context.Context) *rx.Signal[[]string] {
	ticks := rx.NewEqual(r.Selection.IDs(rx.Untracked()), slices.Equal[[]string])
	rx.WatchSync(ctx, func(t *rx.Track) {
		r.ids.OrderVersion(t)
		chosen := r.Selection.IDs(t)
		ticks.Set(chosen)
		rx.AfterCommit(ctx, func() { ticks.Set(r.Selection.IDs(rx.Untracked())) })
	})
	return ticks
}

// ticked is a press on one box or on the one for all. With Shift one press reaches from the last box to this one.
func (s *Selection) ticked(ids []string) {
	before, now := setOf(s.ids.Peek()), setOf(ids)
	var changed []string
	for _, id := range append(slices.Clone(ids), s.ids.Peek()...) {
		if before[id] != now[id] {
			changed = append(changed, id)
		}
	}
	if len(changed) == 1 {
		s.pick(changed[0], now[changed[0]])
		return
	}
	s.ids.Set(ids)
}

func (r *recordTable) columns(ctx context.Context) []widgets.Column[string] {
	out := make([]widgets.Column[string], len(r.Columns), len(r.Columns)+1)
	for i, column := range r.Columns {
		out[i] = widgets.Column[string]{
			ID: column.ID, Title: column.Title, Sortable: column.Sorts && !r.Plain, Numeric: column.Numeric || column.Part == FigurePart, RowHeader: column.Part == NamePart,
			NoWrap: column.Part == FigurePart || column.Numeric || (i == 0 && column.Part != NamePart),
			// The rows come sorted.
			Less: func(string, string) int { return 0 },
			Cell: func(ctx context.Context, id string) h.Node { return r.cell(ctx, id, column) },
		}
	}
	out[0].Value = func(id string) string { row, _ := r.rows.Peek(id); return row.Title }
	if r.Menus {
		out = append(out, widgets.Column[string]{ID: "menu", Title: kit.Msg("web.table.more"), Align: widgets.AlignEnd, NoWrap: true, Cell: r.menu})
	}
	return out
}

// cell draws one part of a record. It knows its row, for the focus and the picture of the page.
func (r *recordTable) cell(ctx context.Context, id string, column RecordColumn) h.Node {
	item := liveRow{r.rows, id}
	shape := func(t *rx.Track) string {
		row := item.Get(t)
		return shapeOf(row) + " " + boolText(r.buttonsHere(row, column)) + " " + boolText(at(row.Facts, column.Fact).Paper != "")
	}
	if column.Part == NamePart {
		r.focus.watchRowShape(ctx, id, shape)
	}
	return h.Div(r.place(item), h.Data("short", boolText(column.short())), h.Key(shape, func(ctx context.Context, _ string) h.Node {
		switch column.Part {
		case NamePart:
			return r.name(ctx, item, id)
		case FigurePart:
			if row := item.Peek(); row.Total == nil && row.Reading == "" {
				return h.Fragment()
			}
			return h.Span(tableFigure.Sheet(), rowEnd(ctx, item))
		}
		if r.buttonsHere(item.Peek(), column) {
			if at(item.Peek().Facts, column.Fact).Paper != "" {
				return h.Fragment(
					r.buttons(ctx, item),
					h.Span(onPaper(), h.Text(func(t *rx.Track) string { return at(item.Get(t).Facts, column.Fact).Paper })),
				)
			}
			return r.buttons(ctx, item)
		}
		fact := func(t *rx.Track) Fact { return at(item.Get(t).Facts, column.Fact) }
		return tableFact(ctx, fact)
	}))
}

// tableFact is a fact in its column, as a link when it leads somewhere.
func tableFact(ctx context.Context, fact rx.Getter[Fact]) h.Node {
	text := h.Span(factStyle.Sheet(), toneAttr(func(t *rx.Track) Tone { return fact(t).Tone }), factSign(ctx, fact), h.Text(func(t *rx.Track) string { return fact(t).Text }))
	return h.IfElse(func(t *rx.Track) bool { return fact(t).Href != "" }, func(ctx context.Context) h.Node {
		return link(ctx, func(t *rx.Track) string { return fact(t).Href }, factLink.Sheet(), h.Data(changesKey, ""), h.TabIndex(-1),
			h.BindAttr("aria-label", func(t *rx.Track) string { return cmp.Or(fact(t).Label, fact(t).Text) }), text)
	}, func(context.Context) h.Node { return text })
}

// place ties a cell to its row, which the table of the widget does not do.
func (r *recordTable) place(item liveRow) h.Item {
	return h.Group(tableCell.Sheet(), layered(), h.Data("row", item.id), RowsOpts{Pointed: r.Pointed}.pointedAt(item))
}

func (r *recordTable) name(ctx context.Context, item liveRow, id string) h.Node {
	parts := []h.Item{rowTitle(ctx, RowsOpts{}, item, a11y.UseID(ctx, "row")), Pencilled(ctx, id)}
	if details := rowDetails(ctx, item, true); len(details) > 0 {
		parts = append(parts, h.Div(append(details, tableLines.Sheet())...))
	}
	placed := slices.ContainsFunc(r.Columns, func(c RecordColumn) bool { return r.buttonsHere(item.Peek(), c) })
	if len(item.Peek().Actions) > 0 && !placed {
		parts = append(parts, r.buttons(ctx, item))
	}
	return h.Fragment(parts...)
}

// short reports whether a column holds nothing long: an amount, a number or a day.
func (c RecordColumn) short() bool { return c.Part == FigurePart || c.Numeric || c.Short }

func (r *recordTable) buttonsHere(row Row, column RecordColumn) bool {
	return column.Buttons && len(row.Actions) > 0 && at(row.Facts, column.Fact).Text == ""
}

func (r *recordTable) buttons(ctx context.Context, item liveRow) h.Node {
	return h.Div(tableButtons.Sheet(), layered(), h.Role("group"), nameText(ctx, item, "web.row.actions").Attr(ctx, "aria-label"), rowActions(ctx, item))
}

func (r *recordTable) menu(ctx context.Context, id string) h.Node {
	item := liveRow{r.rows, id}
	shape := holdShape(func(t *rx.Track) string { return entriesShape(item.Get(t).Menu) })
	return h.Div(r.place(item), h.Key(shape.get, func(drawn context.Context, _ string) h.Node {
		if len(item.Peek().Menu) == 0 {
			return h.Fragment()
		}
		return h.Div(tableMenu.Sheet(), layered(), h.Data(controlKey, menuControl), rowMenu(drawn, item, r.focus.opens(ctx, shape.open)))
	}))
}

func (r *recordTable) places(t *rx.Track) []place {
	ids := r.ids.All(t)
	out := make([]place, len(ids))
	for i, id := range ids {
		out[i] = place{row: id}
	}
	return out
}

// liveRow reads the newest data of one row. A row that has just left is empty.
type liveRow struct {
	rows *rx.KeyedList[string, Row]
	id   string
}

// Get reads the row and follows it.
func (r liveRow) Get(t *rx.Track) Row { row, _ := r.rows.Get(t, r.id); return row }

// Peek reads the row once.
func (r liveRow) Peek() Row { row, _ := r.rows.Peek(r.id); return row }

const (
	// recordsKey marks the element around the table.
	recordsKey = "records"
	// changesKey marks a fact that can be changed with a press.
	changesKey = "changes"
)

// recordTableRules keep the headings below the bar of the app while the rows go by. For that the box of the
// table must not scroll by itself. What gets the focus stays clear of them. Plain tables inside a drawer
// stay frameless, compact and non-sticky.
func recordTableRules() []css.GlobalRule {
	const (
		box    = "[data-" + recordsKey + "]"
		framed = box + `:not([data-plain="true"])`
		plain  = box + `[data-plain="true"]`
	)
	return []css.GlobalRule{
		css.Global(css.LayerWhen, framed+` [role="region"]`, css.Decls("overflow: visible"), css.Container("not "+abreastList, css.Decls("overflow-x: auto"))),
		css.Global(css.LayerWhen, framed+" thead tr", css.Decls("background: none")),
		css.Global(css.LayerWhen, framed+" thead th", css.Decls("position: sticky; inset-block-start: "+barHeight+"; z-index: 2; box-shadow: inset 0 calc(-1 * var(--fw-border-width)) var(--fw-border-strong)"), css.Container("not "+abreastList, css.Decls("position: static; white-space: normal; overflow-wrap: normal; word-break: normal"))),
		css.Global(css.LayerWhen, framed+` tbody td[data-nowrap="true"]`, css.Container("not "+abreastList, css.Decls("white-space: normal"))),
		// A button names a category or an account here, whose name can be long.
		css.Global(css.LayerWhen, framed+` tbody td [data-short="false"] :is(button, button *)`, css.Decls("white-space: normal; overflow-wrap: break-word; text-align: start")),
		// Keep a definite word-width floor on framed tables so overflow-wrap: anywhere on a long payee does not crush sibling columns at 1024px.
		// A percentage inside min() is indefinite during auto table sizing, so use a fixed rem length.
		css.Global(css.LayerWhen, framed+` [data-short="false"]`, css.Decls("min-inline-size: 5.5rem")),
		// More room to press than the word has, without a taller heading.
		css.Global(css.LayerWhen, framed+" thead button", css.Decls("padding-block: var(--fw-space-2xs); margin-block: calc(-1 * var(--fw-space-2xs))")),
		css.Global(css.LayerWhen, framed+" thead th:first-child", css.Decls("border-start-start-radius: var(--fw-radius-md)")),
		css.Global(css.LayerWhen, framed+" thead th:last-child", css.Decls("border-start-end-radius: var(--fw-radius-md)")),
		// Plain tables inside drawers: no frame, no background, quiet non-sticky headings, flush edges.
		css.Global(css.LayerWhen, plain+` [role="region"]`, css.Decls("border: none; border-radius: 0; overflow-x: auto")),
		css.Global(css.LayerWhen, plain+" thead tr", css.Decls("background: none")),
		css.Global(css.LayerWhen, plain+" thead th", css.Decls("position: static; background: none; font-size: var(--fw-text-sm); font-weight: var(--fw-weight-medium); color: var(--fw-muted); border-bottom: var(--fw-line-subtle); padding-block: var(--fw-space-2xs); padding-inline: var(--fw-space-xs)")),
		css.Global(css.LayerWhen, plain+" tbody tr", css.Decls("background: none")),
		css.Global(css.LayerWhen, plain+" tbody :is(td, th)", css.Decls("padding-block: var(--fw-space-xs); padding-inline: var(--fw-space-xs); font-size: var(--fw-text-md)")),
		css.Global(css.LayerWhen, plain+" :is(thead, tbody) tr > :first-child", css.Decls("padding-inline-start: 0")),
		css.Global(css.LayerWhen, plain+" :is(thead, tbody) tr > :last-child", css.Decls("padding-inline-end: 0")),
		css.Global(css.LayerWhen, plain+" tbody tr:last-child :is(td, th)", css.Decls("border-bottom: none")),
		// The row under the pointer shows which of its facts can be changed.
		css.GlobalMedia(css.LayerWhen, "(hover: hover)", box+" tbody tr:hover [data-"+changesKey+"]", css.Decls("text-decoration-line: underline")),
		css.Global(css.LayerWhen, framed+" tbody :is(a, button, input)", css.Decls("scroll-margin-top: calc("+barHeight+" + 2 * var(--fw-touch-target))")),
	}
}

var (
	tableFrame = ds.Lazy{Build: func() css.Sheet {
		return css.Style(
			css.Decls("container-type: inline-size; min-width: 0; --row-inset: 0px; border-radius: var(--fw-radius-md); background: var(--fw-surface)"),
			css.AttrSel(`[data-plain="true"]`, css.Decls("border-radius: 0; background: none")),
		)
	}}
	// With little room the columns stand closer together, so that nothing scrolls sideways.
	tableRoom = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Container("not "+abreastList, css.Decls("--fw-space-sm: var(--fw-space-xs)")))
	}}
	// Under a finger the link of the title covers the cell it is in. In a wide table an amount, a number or a day
	// stays on one line. Other words may take more, or a very long name would make the table wider than the page.
	tableCell = ds.Lazy{Build: func() css.Sheet {
		return css.Style(
			css.Decls("position: relative; min-width: 0"),
			css.AttrSel(`[data-short="true"]`, css.Container(abreastList, css.Decls("white-space: nowrap"))),
			css.AttrSel(`[data-short="false"]`, css.Decls("overflow-wrap: anywhere")),
		)
	}}
	factLink = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("border-radius: var(--fw-radius-sm); color: var(--fw-muted); text-decoration: none dotted; text-underline-offset: var(--fw-size-underline-offset)"),
			css.Media("(hover: hover)", css.Hover(css.Decls("text-decoration-style: solid"))),
			ds.FocusRing, css.Media(ds.Coarse, css.After(css.Decls(`content: ""; position: absolute; inset: 0`))))
	}}
	tableLines = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; justify-items: start; font-weight: var(--fw-weight-regular)"))
	}}
	// The buttons and the menu are no taller than the words, so that every row has the same height.
	tableButtons = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; z-index: 1; display: flex; flex-wrap: wrap; gap: var(--fw-space-2xs); margin-block: calc(-1 * var(--fw-space-2xs))"))
	}}
	tableMenu = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; z-index: 1; display: flex; justify-content: end; margin-block: calc(-1 * var(--fw-space-2xs))"))
	}}
	tableFigure = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("font-weight: var(--fw-weight-medium); font-variant-numeric: tabular-nums lining-nums"))
	}}
)
