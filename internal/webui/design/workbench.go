// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strconv"
	"sync/atomic"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// WorkbenchOpts parameterises Workbench.
type WorkbenchOpts struct {
	// List is what there is, Canvas the open one itself, and Inspector its settings. Without an
	// Inspector there are two parts, as for a conversation.
	List, Canvas, Inspector     func(context.Context) h.Node
	CanvasLabel, InspectorLabel kit.Text // name the two parts, and the switch between them on a phone
	// Open reports that one is open. In narrow windows it then takes the place of the list.
	Open rx.Getter[bool]
	// ShowList controls whether the left list column is shown on wide screens (defaults to true when nil).
	ShowList rx.Getter[bool]
	// Back leads from there to the list: "All tiles". Close runs when it is pressed. It may ask first
	// and leave the work open.
	Back  kit.Text
	Close func()
}

var (
	benchStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); align-items: start; gap: var(--fw-space-lg)"),
			css.Media(besideRail,
				css.AttrSel(`[data-parts="2"]`,
					css.Decls("grid-template-columns: minmax(0, min(20rem, 33%)) minmax(0, 1fr)"),
					css.AttrSel(`[data-list="hidden"]`, css.Decls("grid-template-columns: minmax(0, 1fr) minmax(0, 1fr)"))),
				css.AttrSel(`[data-parts="3"]`, css.Decls("grid-template-columns: minmax(0, 3fr) minmax(0, 5fr) minmax(0, 5fr)"))))
	}}
	benchHeadStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--fw-space-xs) var(--fw-space-md)"))
	}}
	// Without a display of its own, so that the hidden attribute works.
	benchPartStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("min-width: 0; border-radius: var(--fw-radius-md)"), ds.FocusRing)
	}}
)

// The two sides of the switch on a phone.
const (
	benchSettings = "settings"
	benchPreview  = "preview"
)

// Workbench shows a list, the open thing and its settings beside each other where the list of pages
// is always there. In narrower windows the open thing takes the place of the list, with its settings
// below. On a phone a switch changes between the two, and the settings come first.
//
// Every part stays on the page while it is hidden, so nothing typed is lost with the switch or when
// the window changes. Leaving gives the focus back to what was pressed in the list.
func Workbench(ctx context.Context, o WorkbenchOpts) h.Node {
	wide, phone := observers.MatchMedia(ctx, besideRail), observers.MatchMedia(ctx, ds.BelowMD)
	side := rx.New(benchSettings)
	alone := func(t *rx.Track) bool { return !wide(t) && o.Open(t) }
	switched := func(t *rx.Track) bool { return o.Inspector != nil && phone(t) && alone(t) }
	hidden := func(part string) h.Item {
		return h.HiddenIf(func(t *rx.Track) bool {
			return !wide(t) && !o.Open(t) || switched(t) && side.Get(t) != part
		})
	}

	showList := o.ShowList
	if showList == nil {
		showList = rx.Const(true)
	}
	parts := func(t *rx.Track) string {
		n := 1
		if showList(t) {
			n++
		}
		if o.Inspector != nil {
			n++
		}
		return strconv.Itoa(n)
	}
	listState := func(t *rx.Track) string {
		if !showList(t) {
			return "hidden"
		}
		return ""
	}
	hideList := func(t *rx.Track) bool { return alone(t) || !showList(t) }
	bench, list, canvas, inspector := &h.ElRef{}, &h.ElRef{}, &h.ElRef{}, &h.ElRef{}
	focusOpen := func() {
		focusWorkbenchOpen(o.Inspector != nil, switched, side, canvas, inspector)
	}
	items := []h.Item{benchStyle.Sheet(), h.Ref(bench), h.Data("workbench", ""), h.BindAttr("data-parts", parts), h.BindAttr("data-list", listState),
		returnToList(ctx, o.Open, list, func() {
			side.Set(benchSettings)
			rx.AfterCommit(ctx, focusOpen)
		}),
		h.OnMount(func(ctx context.Context, _ *h.ElRef) {
			if !o.Open(rx.Untracked()) {
				return
			}
			move := func() {
				if !holdsFocus(bench) {
					focusOpen()
				}
			}
			rx.AfterCommit(ctx, move)
			rx.After(ctx, 0, move)
		}),
		h.If(alone, func(ctx context.Context) h.Node {
			head := []h.Item{benchHeadStyle.Sheet(), Button(ctx, kit.ButtonOpts{Label: o.Back, Leading: IconBack.Draw, Variant: kit.Ghost, OnClick: o.Close})}
			return h.Div(append(head, h.If(switched, func(ctx context.Context) h.Node {
				return Segmented(ctx, kit.SegmentedOpts{Label: o.CanvasLabel, Value: side, Options: []kit.Option{
					{Value: benchSettings, Label: o.InspectorLabel}, {Value: benchPreview, Label: o.CanvasLabel},
				}})
			}))...)
		}),
		h.Div(benchPartStyle.Sheet(), h.Ref(list), h.Data("bench-list", ""), h.TabIndex(-1), h.HiddenIf(hideList), o.List(ctx)),
		h.Div(benchPartStyle.Sheet(), h.Ref(canvas), h.Role("region"), o.CanvasLabel.Attr(ctx, "aria-label"), h.TabIndex(-1), hidden(benchPreview), o.Canvas(ctx)),
	}
	if o.Inspector != nil {
		items = append(items, h.Div(benchPartStyle.Sheet(), h.Ref(inspector), h.Role("region"), o.InspectorLabel.Attr(ctx, "aria-label"), h.TabIndex(-1), hidden(benchSettings), o.Inspector(ctx)))
	}
	return h.Div(items...)
}

// focusWorkbenchOpen moves focus into the opened workbench region (its first field when already
// drawn, otherwise the labeled region itself) so focus never drops to body when the list hides or
// swaps out.
func focusWorkbenchOpen(hasInspector bool, switched rx.Getter[bool], side *rx.Signal[string], canvas, inspector *h.ElRef) {
	primary := canvas
	if hasInspector && inspector != nil && inspector.IsConnected() && (!switched(rx.Untracked()) || side.Peek() == benchSettings) {
		primary = inspector
	}
	if primary == nil || !primary.IsConnected() {
		return
	}
	for _, field := range primary.FindAll("textarea, input, select") {
		if !field.IsConnected() || field.Closest("[disabled]").IsConnected() || field.Closest(`[type="hidden"]`).IsConnected() {
			continue
		}
		field.Focus()
		return
	}
	primary.Focus()
}

// returnToList remembers what had the focus in the list, and gives it back when the work is closed.
// opened runs each time something is opened.
func returnToList(ctx context.Context, open rx.Getter[bool], list *h.ElRef, opened func()) h.Item {
	var pressed atomic.Pointer[h.ElRef]
	was := open(rx.Untracked())
	rx.WatchSync(ctx, func(t *rx.Track) {
		now := open(t)
		if now == was {
			return
		}
		was = now
		if now {
			opened()
			return
		}
		rx.AfterCommit(ctx, func() {
			if el := pressed.Load(); el != nil && el.IsConnected() {
				el.Focus()
				return
			}
			list.Focus()
		})
	})
	return h.Delegate("focusin", "a, button", func(e h.Event) {
		if e.MatchedEl().Closest("[data-bench-list]").IsConnected() {
			pressed.Store(e.MatchedEl())
		}
	})
}
