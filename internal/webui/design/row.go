// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/stopgap"
)

// maxActions is how many buttons a row may show. More would crowd out the record itself.
const maxActions = 2

// drawRow draws the parts a row has now. Their texts follow item. onMenu hears when its menu opens
// and closes, and may be nil.
func drawRow(ctx context.Context, o RowsOpts, item rx.Read[Row], tree rx.Getter[bool], onMenu func(open bool)) h.Node {
	selection := o.Selection
	row, id := item.Peek(), a11y.UseID(ctx, "row")
	var parts []h.Item
	left := func(ctx context.Context) h.Node { return rowLeft(ctx, o, item, row, tree) }
	title := func(ctx context.Context) h.Node { return h.Fragment(rowTitle(ctx, o, item, id), briefDetail(item)) }
	var sign h.Item = h.Fragment()
	if row.Sign != "" {
		sign = signBefore(ctx, func(t *rx.Track) string { return item.Get(t).Sign })
	}
	titlePlace := h.Group()
	if o.Abreast {
		titlePlace = css.BindProp("--title-end", func(t *rx.Track) string { return strconv.Itoa(titleEnd(item.Get(t))) })
	}
	figure := row.Reading != "" || row.Total != nil
	besideIt := h.Data("figure", strconv.FormatBool(row.figureMoves()))
	if selection == nil {
		parts = append(parts, left(ctx), h.Div(rowTitleStyle.Sheet(), titlePlace, besideIt, sign, title(ctx)))
	} else {
		parts = append(parts, h.IfElse(selection.active, func(ctx context.Context) h.Node { return selection.rowBox(ctx, item, id) }, left),
			h.Div(rowTitleStyle.Sheet(), titlePlace, besideIt, sign, h.IfElse(selection.active, func(context.Context) h.Node { return rowLabel(item, id) }, title)))
	}
	details := rowDetails(ctx, item, o.Abreast)
	lines, below := len(details), h.Fragment()
	if len(details) > 0 {
		below = h.Div(append(details, rowDetailsStyle.Sheet(), h.Data("beside", strconv.FormatBool(row.hasCourse())))...)
	}
	abreast := o.Abreast && !row.Brief && len(row.Facts) > 0
	if abreast {
		nothing := func(t *rx.Track) string { return boolText(lines == 0 && firstWords(item.Get(t).Facts, 0) == maxFacts) }
		below = h.Div(abreastLines.Sheet(), h.BindAttr("data-none", nothing), factsAbreast(ctx, item), below)
	}
	short := row.short() && (abreast || lines == 1)
	if !short {
		parts = append(parts, below)
	}
	if row.Brief && len(row.Facts) > 0 {
		parts = append(parts, h.Div(briefFactsStyle.Sheet(), facts(ctx, item)))
	}
	if row.Meter != nil {
		parts = append(parts, h.Div(rowMeterStyle.Sheet(), meter(func(t *rx.Track) Meter { return newest(item.Get(t).Meter) }, id+"-meter", id)))
	}
	if row.Meter == nil && len(row.Shares) > 0 {
		parts = append(parts, h.Div(rowMeterStyle.Sheet(), shareBar(ctx, item)))
	}
	if row.hasCourse() {
		parts = append(parts, courseLine(item))
	}
	if figure {
		parts = append(parts, h.Div(rowEndStyle.Sheet(), h.Data("moves", strconv.FormatBool(row.figureMoves())), rowEnd(ctx, item)))
	}
	if len(row.Actions) > 0 {
		last := row.Actions[min(maxActions, len(row.Actions))-1]
		underTitle := h.Group()
		if row.short() && !abreast && lines == 0 {
			underTitle = h.Data("under-title", "true")
		}
		buttons := h.Div(rowActionsStyle.Sheet(), onScreen(), bare(last), besideIt, underTitle, inFactPlace(o, item), h.Data("compact", strconv.FormatBool(row.compact)), h.Data("brief", strconv.FormatBool(row.Brief)), h.Role("group"), nameText(ctx, item, "web.row.actions").Attr(ctx, "aria-label"), rowActions(ctx, item))
		if short {
			buttons = h.Div(shortLineStyle.Sheet(), h.Data("abreast", strconv.FormatBool(abreast)), below, buttons)
		}
		parts = append(parts, buttons)
	}
	if row.Switch != nil {
		parts = append(parts, h.Div(rowActionsStyle.Sheet(), onScreen(), h.Data("compact", "true"), besideIt, inFactPlace(o, item), rowSwitch(ctx, item)))
	}
	if len(row.Menu) > 0 {
		parts = append(parts, h.Div(rowMenuStyle.Sheet(), onScreen(), layered(), besideIt, h.Data(controlKey, menuControl), rowMenu(ctx, item, onMenu)))
	}
	return h.Fragment(parts...)
}

// rowLeft draws the leading control of a row: its tick box, fold arrow, or picture.
func rowLeft(ctx context.Context, o RowsOpts, item rx.Read[Row], row Row, tree rx.Getter[bool]) h.Node {
	if row.Tick != nil {
		return h.Div(tickStyle.Sheet(), tick(ctx, item))
	}
	if o.OnFold == nil {
		if row.Picture != nil {
			return rowPicture(item)
		}
		return h.Fragment()
	}
	other := func(context.Context) h.Node { return h.Fragment() }
	if row.Picture != nil {
		other = func(context.Context) h.Node { return rowPicture(item) }
	}
	return h.IfElse(tree, func(ctx context.Context) h.Node { return rowArrow(ctx, o, item) }, other)
}

// figureMoves reports that what stands at the edge gets a line of its own in a narrow list.
func (r Row) figureMoves() bool { return r.Total != nil || r.Reading != "" && !r.BriefReading }

// short reports that nothing but a line of details is between the title and the buttons, so that in a
// narrow list they can share a line.
func (r Row) short() bool {
	return len(r.Actions) > 0 && !r.compact && !r.Brief && r.Meter == nil && len(r.Shares) == 0 && !r.hasCourse()
}

// menuControl is on the element around the menu's button, which also holds the popup.
const menuControl = "menu"

func rowTitle(ctx context.Context, o RowsOpts, item rx.Read[Row], id string) h.Node {
	title := []h.Item{titleLink.Sheet(), h.ID(id), rowText(item, func(r Row) string { return r.Title })}
	if item.Peek().Href == "" {
		return h.Span(title...)
	}
	title = append(title, h.Data(controlKey, "title"), h.Data(walkKey, id))
	if o.OnFold != nil && len(item.Peek().Rows) > 0 {
		title = append(title, arrowKeys(func() bool { return item.Peek().Folded }, func(want bool) { o.OnFold(item.Peek().ID, want) }))
	}
	return link(ctx, func(t *rx.Track) string { return item.Get(t).Href }, title...)
}

// rowDetails are the quieter lines under the title.
func rowDetails(ctx context.Context, item rx.Read[Row], abreast bool) []h.Item {
	var lines []h.Item
	row := item.Peek()
	if row.Detail != "" && !row.Brief {
		lines = append(lines, h.Span(detailStyle.Sheet(), rowText(item, func(r Row) string { return r.Detail })))
	}
	if len(row.Facts) > 0 && !row.Brief && !abreast {
		lines = append(lines, facts(ctx, item))
	}
	if row.Reading == "" && row.Total != nil && len(row.Total.Missing) > 0 {
		tongue := Tongue(ctx)
		lines = append(lines, h.Span(factStyle.Sheet(), h.Text(func(t *rx.Track) string {
			tongue(t)
			return missingText(ctx, item.Get(t).Total)
		})))
	}
	if row.Note != "" {
		lines = append(lines, h.Span(factStyle.Sheet(), toneAttr(func(t *rx.Track) Tone { return item.Get(t).NoteTone }),
			rowText(item, func(r Row) string { return r.Note })))
	}
	return lines
}

// briefDetail is the detail of a brief row, which follows the title on its line.
func briefDetail(item rx.Read[Row]) h.Node {
	if row := item.Peek(); !row.Brief || row.Detail == "" {
		return h.Fragment()
	}
	return h.Fragment(h.T(" "), h.Span(detailStyle.Sheet(), rowText(item, func(r Row) string { return r.Detail })))
}

func rowText(item rx.Read[Row], pick func(Row) string) h.Node {
	return h.Text(func(t *rx.Track) string { return pick(item.Get(t)) })
}

func facts(ctx context.Context, item rx.Read[Row]) h.Node {
	peek := item.Peek().Facts
	line := make([]h.Item, 1, 1+len(peek))
	line[0] = factsStyle.Sheet()
	for i, f := range peek {
		fact := func(t *rx.Track) Fact { return at(item.Get(t).Facts, i) }
		var sign h.Item = h.Fragment()
		if f.Sign != "" {
			sign = factSign(ctx, fact)
		}
		line = append(line, h.Span(factStyle.Sheet(), h.BindAttr("data-none", func(t *rx.Track) string { return boolText(fact(t).Text == "") }), toneAttr(func(t *rx.Track) Tone { return fact(t).Tone }), sign, h.Text(func(t *rx.Track) string { return fact(t).Text })))
	}
	return h.Div(line...)
}

func missingText(ctx context.Context, total *kernel.Total) string {
	missing := newest(total).Missing
	return i18n.Plural(ctx, "web.row.missing", float64(len(missing)), i18n.Str("currencies", Listed(ctx, missing)))
}

type endKey struct {
	reading  string
	tone     Tone
	signed   bool
	minor    int64
	currency string
}

func rowEnd(ctx context.Context, item rx.Read[Row]) h.Node {
	return h.Key(func(t *rx.Track) endKey {
		r := item.Get(t)
		m := newest(r.Total).Amount
		return endKey{reading: r.Reading, tone: r.Tone, signed: r.Signed, minor: m.Amount, currency: m.Currency}
	}, func(ctx context.Context, _ endKey) h.Node {
		row := item.Peek()
		if row.Reading != "" {
			return h.Span(toneText.Sheet(), h.Attr("data-tone", string(row.Tone)), h.T(row.Reading))
		}
		return Amount(ctx, AmountOpts{Value: newest(row.Total).Amount, Tone: row.Tone, Signed: row.Signed})
	})
}

// tick is a checkbox that shows what the data says. A press asks for the change; when the command is
// refused the box has not moved.
func tick(ctx context.Context, item rx.Read[Row]) h.Node {
	now := func(t *rx.Track) Tick { return newest(item.Get(t).Tick) }
	done, change := follow(ctx, func(t *rx.Track) bool { return now(t).Done }, func(want bool) {
		if set := now(rx.Untracked()).Set; set != nil {
			set(want)
		}
	})
	return kit.Checkbox(ctx, kit.CheckboxOpts{
		Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Fn(func(t *rx.Track) string { return now(t).Label }),
			Attrs: []h.Item{fingerTarget.Sheet(), h.Data(controlKey, "tick")}},
		Checked: done, OnChange: change,
	})
}

func rowActions(ctx context.Context, item rx.Read[Row]) h.Node {
	var buttons []h.Item
	peek := item.Peek()
	for i, first := range peek.Actions[:min(maxActions, len(peek.Actions))] {
		o := actionOpts(ctx, first, func(t *rx.Track) widgets.Action { return at(item.Get(t).Actions, i) })
		o.ID = a11y.UseID(ctx, "action")
		if i < len(peek.ActionLabels) && !peek.ActionLabels[i].Zero() {
			o.AriaLabel = kit.Fn(func(t *rx.Track) string {
				labels := item.Get(t).ActionLabels
				if i < len(labels) && !labels[i].Zero() {
					return labels[i].Getter(ctx)(t)
				}
				return at(item.Get(t).Actions, i).Label.Getter(ctx)(t)
			})
		}
		o.IconOnly = peek.compact && first.Leading != nil
		o.Attrs = append(o.Attrs, fingerTarget.Sheet()) // a word can be as short as "Up"
		buttons = append(buttons, Button(ctx, o))
	}
	return h.Fragment(buttons...)
}

// actionButton draws a small button for an action. now returns the newest one in the same place.
func actionButton(ctx context.Context, first widgets.Action, now rx.Getter[widgets.Action]) h.Node {
	return Button(ctx, actionOpts(ctx, first, now))
}

func actionOpts(ctx context.Context, first widgets.Action, now rx.Getter[widgets.Action]) kit.ButtonOpts {
	action := opens(ctx, first)
	attrs := append(slices.Clone(first.Attrs), h.Data(controlKey, "action-"+first.ID))
	if first.Variant == kit.Ghost {
		attrs = append(attrs, h.Data("ghost", ""))
	}
	o := kit.ButtonOpts{
		Common: kit.Common{Size: kit.SizeSm, Attrs: attrs}, Icon: first.Icon, Leading: first.Leading, Variant: first.Variant, Href: action.Href,
		Label: kit.Fn(func(t *rx.Track) string { return now(t).Label.Getter(ctx)(t) }),
		OnClick: func() {
			if click := opens(ctx, now(rx.Untracked())).OnClick; click != nil {
				click()
			}
		},
	}
	if first.Disabled != nil {
		o.Disabled = func(t *rx.Track) bool { disabled := now(t).Disabled; return disabled != nil && disabled(t) }
	}
	if first.Busy != nil {
		o.Busy = func(t *rx.Track) bool { busy := now(t).Busy; return busy != nil && busy(t) }
	}
	return o
}

func rowMenu(ctx context.Context, item rx.Read[Row], onOpen func(open bool)) h.Node {
	label := kit.Fn(func(t *rx.Track) string {
		Tongue(ctx)(t)
		if own := item.Get(t).MenuLabel; !own.Zero() {
			return own.Getter(ctx)(t)
		}
		return i18n.T(ctx, "web.row.more", Named("name", item.Get(t).Title))
	})
	return dotsLazy(ctx, widgets.MenuOpts{
		Common: kit.Common{AriaLabel: label},
		OnSelect: func(id string) {
			if choose := item.Peek().OnMenu; choose != nil {
				choose(id)
			}
		},
		OnOpenChange: onOpen,
	}, func(ctx context.Context) []widgets.MenuEntry {
		return liveEntries(ctx, func(t *rx.Track) []widgets.MenuEntry { return item.Get(t).Menu })
	})
}

// dots is the menu of one record behind three dots.
func dots(ctx context.Context, o widgets.MenuOpts) h.Node {
	items := o.Items
	return dotsLazy(ctx, o, func(context.Context) []widgets.MenuEntry { return items })
}

func dotsLazy(ctx context.Context, o widgets.MenuOpts, buildItems func(context.Context) []widgets.MenuEntry) h.Node {
	o.Size, o.Attrs = kit.SizeSm, []h.Item{wideForFingers()}
	o.IconOnly, o.Leading, o.Variant, o.Placement = true, IconDots.Draw, kit.Ghost, a11y.BottomEnd
	return lazyMenu(ctx, o, buildItems, stopgap.OpenMenuSupported)
}

// nameText is a message with the name of the record in it.
func nameText(ctx context.Context, item rx.Read[Row], key string) kit.Text {
	return kit.Fn(func(t *rx.Track) string {
		Tongue(ctx)(t)
		return i18n.T(ctx, key, Named("name", item.Get(t).Title))
	})
}

// shapeOf says which parts a row has. A row is drawn again when it changes. It is asked for every row
// after every change of the list, so it is put together without fmt.
func shapeOf(r Row) string {
	missing := r.Total != nil && len(r.Total.Missing) > 0
	shape := make([]byte, 0, 128)
	for _, there := range [...]bool{r.Brief, r.Href != "", r.Tick != nil, r.Sign != "", r.Picture != nil, r.Detail != "", missing, r.Note != "", r.Total != nil,
		r.Reading != "", r.Meter != nil, len(r.Shares) > 0, r.hasCourse(), r.Switch != nil, len(r.Rows) > 0} {
		shape = appendBit(shape, there)
	}
	shape = strconv.AppendInt(append(shape, ' '), int64(len(r.Facts)), 10)
	for _, f := range r.Facts {
		shape = appendBit(shape, f.Sign != "")
	}
	shape = strconv.AppendInt(append(shape, ' '), int64(len(r.ActionLabels)), 10)
	for _, a := range r.Actions {
		shape = appendAction(append(shape, ' '), a)
	}
	return string(appendEntries(shape, r.Menu))
}

func appendBit(to []byte, on bool) []byte {
	if on {
		return append(to, '1')
	}
	return append(to, '0')
}

func actionShape(a widgets.Action) string { return string(appendAction(nil, a)) }

func appendAction(to []byte, a widgets.Action) []byte {
	to = strconv.AppendQuote(to, a.ID)
	to = strconv.AppendQuote(to, a.Href)
	to = strconv.AppendInt(to, int64(a.Variant), 10)
	return appendBit(appendBit(append(to, ' '), a.Disabled != nil), a.Busy != nil)
}

// newest reads a part that may be gone: its texts follow the data until the row is drawn again.
func newest[T any](part *T) T {
	if part == nil {
		var zero T
		return zero
	}
	return *part
}

// at is newest for a list.
func at[T any](list []T, i int) T {
	if i >= len(list) {
		var zero T
		return zero
	}
	return list[i]
}
