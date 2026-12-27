// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// selectBox is a box for one record or for a group of them, which is half ticked when only some are
// chosen.
type selectBox struct {
	id    string
	label kit.Text
	ids   rx.Getter[[]string]
	press func(chosen bool)
	attrs []h.Item
}

func (s *Selection) box(ctx context.Context, o selectBox) h.Node {
	all := func(t *rx.Track) bool { all, _ := s.chosen(t, o.ids(t)); return all }
	ticked := rx.New(all(rx.Untracked()))
	rx.WatchSync(ctx, func(t *rx.Track) { ticked.Set(all(t)) })
	return kit.Checkbox(ctx, kit.CheckboxOpts{
		Common:  kit.Common{ID: o.id, Size: kit.SizeSm, AriaLabel: o.label, Attrs: append(o.attrs, fingerTarget.Sheet())},
		Checked: ticked, Mixed: func(t *rx.Track) bool { _, some := s.chosen(t, o.ids(t)); return some },
		OnChange: func(bool) {
			o.press(!all(rx.Untracked()))
			ticked.Set(all(rx.Untracked()))
		},
	})
}

// rowBox stands where the tick was. The arrow keys visit it instead of the title.
func (s *Selection) rowBox(ctx context.Context, item rx.Read[Row], titleID string) h.Node {
	id := item.Peek().ID
	return h.Div(tickStyle.Sheet(), s.box(ctx, selectBox{
		id: titleID + "-box", label: nameText(ctx, item, "web.select.row"), ids: rx.Const([]string{id}),
		press: func(chosen bool) { s.pick(id, chosen) }, attrs: []h.Item{h.Data(controlKey, "title"), h.Data(walkKey, titleID)},
	}))
}

// rowLabel is the title while selecting. The whole row is a press on its box.
func rowLabel(item rx.Read[Row], titleID string) h.Node {
	return h.Label(rowLabelStyle.Sheet(), h.ID(titleID), h.HtmlFor(titleID+"-box"), rowText(item, func(r Row) string { return r.Title }))
}

func (s *Selection) groupBox(ctx context.Context, o RowsOpts, group rx.Read[Group]) h.Node {
	ids := func(t *rx.Track) []string {
		rows := flatten(o, group.Get(t).Rows, true)
		out := make([]string, len(rows))
		for i, row := range rows {
			out[i] = row.ID
		}
		return out
	}
	language := i18n.Locale(ctx)
	label := kit.Fn(func(t *rx.Track) string {
		language(t)
		return i18n.T(ctx, "web.select.group", i18n.Str("group", group.Get(t).Title))
	})
	return h.If(func(t *rx.Track) bool { return s.active(t) && len(group.Get(t).Rows) > 0 }, func(ctx context.Context) h.Node {
		return h.Div(tickStyle.Sheet(), s.box(ctx, selectBox{label: label, ids: ids, press: func(chosen bool) { s.put(ids(rx.Untracked()), chosen) }}))
	})
}

// mark sets off the rows that are chosen.
func (s *Selection) mark(id string) h.Item {
	if s == nil {
		return h.Group()
	}
	return h.BindAttr("data-chosen", func(t *rx.Track) string {
		if slices.Contains(s.ids.Get(t), id) {
			return "true"
		}
		return ""
	})
}

// watchShift notes whether Shift is held, because a press on a box does not say so.
func (s *Selection) watchShift() h.Item {
	note := func(e h.Event) { s.extend.set(e.ShiftKey()) }
	return h.Group(h.On("pointerdown", note), h.On("keydown", note),
		h.BindAttr("data-selecting", func(t *rx.Track) string {
			if s.active(t) {
				return "true"
			}
			return ""
		}))
}

// selectKey handles the keys that select, and reports whether e was one of them.
func (k *focusKeeper) selectKey(e h.Event) bool {
	s, at := k.selection, placeOf(e.MatchedEl())
	if s == nil || at.row == "" {
		return false
	}
	selecting := s.active(rx.Untracked())
	switch {
	case e.Key() == " " && !selecting && !e.ShiftKey():
		e.PreventDefault() // the page would scroll
		s.start(func() bool { return k.focus(at) }, at.row)
		rx.AfterCommit(k.ctx, func() { k.focus(at) })
		return true
	case selecting && e.ShiftKey() && (e.Key() == "ArrowDown" || e.Key() == "ArrowUp"):
		e.PreventDefault()
		if next := k.nextRow(e.MatchedEl(), e.Key() == "ArrowDown"); next != nil {
			s.stretch(at.row, placeOf(next).row)
			next.Focus()
		}
		return true
	}
	return false
}

// nextRow is the title of the row below or above, past the headings of groups.
func (k *focusKeeper) nextRow(from *h.ElRef, down bool) *h.ElRef {
	stops := k.list.FindAll("[data-" + walkKey + "]")
	if !down {
		slices.Reverse(stops)
	}
	for _, el := range stops[slices.IndexFunc(stops, func(el *h.ElRef) bool { return el.Data(walkKey) == from.Data(walkKey) })+1:] {
		if placeOf(el).row != "" {
			return el
		}
	}
	return nil
}
