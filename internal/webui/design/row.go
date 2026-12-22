// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// maxActions is how many buttons a row may show. More would crowd out the record itself.
const maxActions = 2

// drawRow draws the parts a row has now. Their texts follow item.
func drawRow(ctx context.Context, item rx.Read[Row]) h.Node {
	row, id := item.Peek(), a11y.UseID(ctx, "row")
	var parts []h.Item
	if row.Tick != nil {
		parts = append(parts, h.Div(tickStyle.Sheet(), tick(ctx, item)))
	}
	parts = append(parts, h.Div(rowTitleStyle.Sheet(), rowTitle(ctx, item, id)))
	if details := rowDetails(ctx, item); len(details) > 0 {
		parts = append(parts, h.Div(append(details, rowDetailsStyle.Sheet())...))
	}
	if row.Meter != nil {
		parts = append(parts, h.Div(rowMeterStyle.Sheet(), meter(func(t *rx.Track) Meter { return newest(item.Get(t).Meter) }, id+"-meter", id)))
	}
	if row.Reading != "" || row.Total != nil {
		parts = append(parts, h.Div(rowEndStyle.Sheet(), rowEnd(ctx, item)))
	}
	if len(row.Actions) > 0 {
		parts = append(parts, h.Div(rowActionsStyle.Sheet(), h.Role("group"), nameText(ctx, item, "web.row.actions").Attr(ctx, "aria-label"), rowActions(ctx, item)))
	}
	if len(row.Menu) > 0 {
		parts = append(parts, h.Div(rowMenuStyle.Sheet(), h.Data(controlKey, menuControl), rowMenu(ctx, item)))
	}
	return h.Fragment(parts...)
}

// menuControl is on the element around the menu's button, which also holds the popup.
const menuControl = "menu"

func rowTitle(ctx context.Context, item rx.Read[Row], id string) h.Node {
	title := []h.Item{titleLink.Sheet(), h.ID(id), rowText(item, func(r Row) string { return r.Title })}
	if item.Peek().Href == "" {
		return h.Span(title...)
	}
	return link(ctx, func(t *rx.Track) string { return item.Get(t).Href }, append(title, h.Data(controlKey, "title"), h.Data(walkKey, id))...)
}

// rowDetails are the quieter lines under the title.
func rowDetails(ctx context.Context, item rx.Read[Row]) []h.Item {
	var lines []h.Item
	row := item.Peek()
	if row.Detail != "" {
		lines = append(lines, h.Span(detailStyle.Sheet(), rowText(item, func(r Row) string { return r.Detail })))
	}
	if len(row.Facts) > 0 {
		lines = append(lines, facts(item))
	}
	if row.Reading == "" && row.Total != nil && len(row.Total.Missing) > 0 {
		lines = append(lines, h.Span(factStyle.Sheet(), rowText(item, func(r Row) string { return missingText(ctx, r.Total) })))
	}
	if row.Note != "" {
		lines = append(lines, h.Span(factStyle.Sheet(), toneAttr(func(t *rx.Track) Tone { return item.Get(t).NoteTone }),
			rowText(item, func(r Row) string { return r.Note })))
	}
	return lines
}

func rowText(item rx.Read[Row], pick func(Row) string) h.Node {
	return h.Text(func(t *rx.Track) string { return pick(item.Get(t)) })
}

func facts(item rx.Read[Row]) h.Node {
	line := []h.Item{factsStyle.Sheet()}
	for i := range item.Peek().Facts {
		fact := func(t *rx.Track) Fact { return at(item.Get(t).Facts, i) }
		line = append(line, h.Span(factStyle.Sheet(), toneAttr(func(t *rx.Track) Tone { return fact(t).Tone }), h.Text(func(t *rx.Track) string { return fact(t).Text })))
	}
	return h.Div(line...)
}

func missingText(ctx context.Context, total *kernel.Total) string {
	missing := newest(total).Missing
	return i18n.Plural(ctx, "web.row.missing", float64(len(missing)), i18n.Str("currencies", strings.Join(missing, ", ")))
}

func rowEnd(ctx context.Context, item rx.Read[Row]) h.Node {
	return h.Key(func(t *rx.Track) string {
		r := item.Get(t)
		return fmt.Sprint(r.Reading, r.Tone, r.Signed, fullAmount(newest(r.Total).Amount))
	}, func(ctx context.Context, _ string) h.Node {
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
	done := rx.New(now(rx.Untracked()).Done)
	rx.WatchSync(ctx, func(t *rx.Track) { done.Set(now(t).Done) })
	return kit.Checkbox(ctx, kit.CheckboxOpts{
		Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Fn(func(t *rx.Track) string { return now(t).Label }),
			Attrs: []h.Item{tickBox.Sheet(), h.Data(controlKey, "tick")}},
		Checked: done,
		OnChange: func(want bool) {
			tick := now(rx.Untracked())
			done.Set(tick.Done)
			if tick.Set != nil {
				tick.Set(want)
			}
		},
	})
}

func rowActions(ctx context.Context, item rx.Read[Row]) h.Node {
	var buttons []h.Item
	for i, first := range item.Peek().Actions[:min(maxActions, len(item.Peek().Actions))] {
		buttons = append(buttons, actionButton(ctx, first, func(t *rx.Track) widgets.Action { return at(item.Get(t).Actions, i) }))
	}
	return h.Fragment(buttons...)
}

// actionButton draws a small button for an action. now returns the newest one in the same place.
func actionButton(ctx context.Context, first widgets.Action, now rx.Getter[widgets.Action]) h.Node {
	action := opens(ctx, first)
	attrs := append(slices.Clone(first.Attrs), h.Data(controlKey, "action-"+first.ID))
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
	return kit.Button(ctx, o)
}

func rowMenu(ctx context.Context, item rx.Read[Row]) h.Node {
	return widgets.Menu(ctx, widgets.MenuOpts{
		Common:   kit.Common{Size: kit.SizeSm, AriaLabel: nameText(ctx, item, "web.row.more")},
		IconOnly: true, Leading: IconDots.Draw, Variant: kit.Ghost, Placement: a11y.BottomEnd,
		Items: liveEntries(ctx, func(t *rx.Track) []widgets.MenuEntry { return item.Get(t).Menu }),
		OnSelect: func(id string) {
			if choose := item.Peek().OnMenu; choose != nil {
				choose(id)
			}
		},
	})
}

// liveEntries returns the entries there are now, with texts and commands that follow the newest
// ones: widgets.Menu keeps the entries it was drawn with.
func liveEntries(ctx context.Context, entries rx.Getter[[]widgets.MenuEntry]) []widgets.MenuEntry {
	out := slices.Clone(entries(rx.Untracked()))
	for i, first := range out {
		now := func(t *rx.Track) widgets.MenuEntry { return at(entries(t), i) }
		out[i].Label = kit.Fn(func(t *rx.Track) string { return now(t).Label.Getter(ctx)(t) })
		out[i].OnSelect = func() {
			if choose := now(rx.Untracked()).OnSelect; choose != nil {
				choose()
			}
		}
		if first.Checked != nil {
			out[i].Checked = func(t *rx.Track) bool { checked := now(t).Checked; return checked != nil && checked(t) }
		}
		if first.Disabled != nil {
			out[i].Disabled = func(t *rx.Track) bool { disabled := now(t).Disabled; return disabled != nil && disabled(t) }
		}
		if len(first.Children) > 0 {
			out[i].Children = liveEntries(ctx, func(t *rx.Track) []widgets.MenuEntry { return now(t).Children })
		}
	}
	return out
}

// nameText is a message with the name of the record in it.
func nameText(ctx context.Context, item rx.Read[Row], key string) kit.Text {
	return kit.Fn(func(t *rx.Track) string { return i18n.T(ctx, key, i18n.Str("name", item.Get(t).Title)) })
}

// shapeOf says which parts a row has. A row is drawn again when it changes.
func shapeOf(r Row) string {
	missing := r.Total != nil && len(r.Total.Missing) > 0
	shape := fmt.Sprint(r.Href != "", r.Tick != nil, r.Detail != "", len(r.Facts), missing, r.Note != "", r.Total != nil, r.Reading != "", r.Meter != nil)
	for _, a := range r.Actions {
		shape += " " + actionShape(a)
	}
	return shape + entriesShape(r.Menu)
}

func actionShape(a widgets.Action) string {
	return fmt.Sprintf("%s %s %d %t %t", a.ID, a.Href, a.Variant, a.Disabled != nil, a.Busy != nil)
}

func entriesShape(entries []widgets.MenuEntry) string {
	var shape strings.Builder
	for _, e := range entries {
		fmt.Fprintf(&shape, " %s %s %t %t %t %t %t(%s)", e.ID, e.Tone, e.Heading, e.Separator, e.Radio, e.Checked != nil, e.Disabled != nil, entriesShape(e.Children))
	}
	return shape.String()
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
