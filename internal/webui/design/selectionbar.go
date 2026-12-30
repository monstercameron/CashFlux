// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// BulkAction is something to do to all chosen records. The first two are buttons, the others stand
// in a menu. Run runs in the background; when it succeeds selecting ends, and when it fails its
// error is shown as it is. Command.Submit returns the right kind of error and offers Undo.
type BulkAction struct {
	ID    string
	Label kit.Text
	Run   func(ids []string) error
	// Open is used instead of Run to ask for more first, usually in a drawer. The selection stays
	// until Selection.End.
	Open func(ids []string)
	// Choices make the action a menu, for example the days to move something to.
	Choices []BulkChoice
}

// BulkChoice is an entry in the menu of a BulkAction, or a heading above some.
type BulkChoice struct {
	ID      string
	Label   kit.Text
	Heading bool
	Run     func(ids []string) error
	open    func(ids []string)
}

// selectionBar is one bar with its Selection.
type selectionBar struct {
	*Selection
	runtime *Runtime
	busy    *rx.Signal[bool]
}

// SelectionBar says how many records are chosen and what can be done to them. It is there while a
// person selects: at the bottom edge on a phone, and at the end of the list elsewhere. Put it after
// the list in the body of the page.
func SelectionBar(ctx context.Context, s *Selection, actions []BulkAction) h.Node {
	bar := &selectionBar{Selection: s, runtime: Use(ctx), busy: rx.New(false)}
	return h.If(s.active, func(ctx context.Context) h.Node { return bar.draw(ctx, actions) })
}

func (b *selectionBar) draw(ctx context.Context, actions []BulkAction) h.Node {
	count := func(t *rx.Track) string { return i18n.Plural(ctx, "web.select.count", float64(len(b.ids.Get(t)))) }
	rx.WatchSync(ctx, func(t *rx.Track) {
		text := count(t)
		rx.AfterCommit(ctx, func() { a11y.Announce(ctx, text, a11y.Polite) })
	})
	bar := &h.ElRef{}
	tongue := Tongue(ctx)
	selectAll := kit.Fn(func(t *rx.Track) string {
		tongue(t)
		if n := len(b.all(t)); n > 0 {
			return i18n.T(ctx, "web.select.allCount", Count("count", n))
		}
		return i18n.T(ctx, "web.select.all")
	})
	return h.Div(barPlace.Sheet(), onScreen(), h.Div(barStyle.Sheet(), h.Ref(bar), h.Role("region"), kit.Msg("web.select.bar").Attr(ctx, "aria-label"),
		h.OnDocument("keydown", func(e h.Event) {
			// A menu, a dialog or a search field has the first claim to Escape.
			if e.Key() == "Escape" && !e.DefaultPrevented() && !e.TargetEditable() && !bar.Closest("[inert]").IsConnected() {
				b.End()
			}
		}),
		h.Div(barSays.Sheet(), h.Span(barCount.Sheet(), h.Text(count)), b.says()),
		Button(ctx, kit.ButtonOpts{
			Common: kit.Common{Size: kit.SizeSm, Disabled: func(t *rx.Track) bool { all, _ := b.chosen(t, b.all(t)); return all }},
			Label:  selectAll, Variant: kit.Ghost, OnClick: func() { b.ids.Set(slices.Clone(b.all(rx.Untracked()))) },
		}),
		h.Div(append(b.buttons(ctx, actions), barActions.Sheet())...),
		h.Div(barClose.Sheet(), Button(ctx, kit.ButtonOpts{
			Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Msg("web.select.stop")}, IconOnly: true, Leading: IconClose.Draw, Variant: kit.Ghost, OnClick: b.End,
		}))))
}

// says is what the chosen records come to.
func (b *selectionBar) says() h.Node {
	if b.Says == nil {
		return h.Fragment()
	}
	return h.Span(barSum.Sheet(), h.Data("sum", ""), h.Text(b.Says))
}

// buttons are the first two actions and a menu with the others.
func (b *selectionBar) buttons(ctx context.Context, actions []BulkAction) []h.Item {
	var out []h.Item
	for _, a := range actions[:min(maxActions, len(actions))] {
		if len(a.Choices) > 0 {
			out = append(out, b.menu(ctx, a.Label, a.Choices))
			continue
		}
		out = append(out, Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: a.ID, Size: kit.SizeSm, Disabled: b.empty}, Label: a.Label, Variant: kit.Secondary, OnClick: func() { b.do(a) },
		}))
	}
	if len(actions) > maxActions {
		out = append(out, b.menu(ctx, kit.Msg("web.more"), others(actions[maxActions:])))
	}
	return out
}

// others are the entries of the last menu. An action with choices becomes a heading above them.
func others(actions []BulkAction) []BulkChoice {
	var out []BulkChoice
	for _, a := range actions {
		out = append(out, BulkChoice{ID: a.ID, Label: a.Label, Heading: len(a.Choices) > 0, Run: a.Run, open: a.Open})
		for _, c := range a.Choices {
			c.ID = a.ID + "-" + c.ID // the same person may be in two of them
			out = append(out, c)
		}
	}
	return out
}

func (b *selectionBar) menu(ctx context.Context, label kit.Text, choices []BulkChoice) h.Node {
	entries := make([]widgets.MenuEntry, len(choices))
	for i, c := range choices {
		entries[i] = widgets.MenuEntry{ID: c.ID, Label: c.Label, Heading: c.Heading}
		if !c.Heading {
			entries[i].OnSelect = func() { b.do(BulkAction{Run: c.Run, Open: c.open}) }
		}
	}
	return Menu(ctx, widgets.MenuOpts{
		Common: kit.Common{Size: kit.SizeSm, Disabled: b.empty}, Label: label, Items: entries, Variant: kit.Secondary, Placement: a11y.TopEnd,
	})
}

func (b *selectionBar) empty(t *rx.Track) bool { return len(b.ids.Get(t)) == 0 }

func (b *selectionBar) do(a BulkAction) {
	if a.Open == nil {
		b.run(a.Run)
	} else if ids := b.ids.Peek(); len(ids) > 0 {
		a.Open(slices.Clone(ids))
	}
}

// run does something to the chosen records, one thing at a time.
func (b *selectionBar) run(do func(ids []string) error) {
	ids := slices.Clone(b.ids.Peek())
	if b.busy.Peek() || do == nil || len(ids) == 0 {
		return
	}
	b.busy.Set(true)
	app.Go(b.runtime.app, func(context.Context) {
		err := do(ids)
		b.busy.Set(false)
		if err != nil {
			b.runtime.Toasts.Show(widgets.Toast{ID: "failed", Tone: widgets.ToneDanger, Text: kit.Lit(err.Error()), Duration: -1})
			return
		}
		b.End()
	})
}
