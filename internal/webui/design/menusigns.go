// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
	"github.com/monstercameron/GoWebFrameWidgets/widgets/glyph"

	"github.com/monstercameron/CashFlux/internal/stopgap"
)

// Matches widgets.Menu's inline wrapper fit while a menu waits for its first open.
var menuFitStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("display: inline-flex; max-width: 100%; min-width: 0"))
}}

// As wide as the place where a menu marks what is chosen, so that all names begin at the same edge.
var entrySignStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("display: inline-flex; flex: none; justify-content: center; inline-size: var(--fw-text-lg)"))
}}

var menuSignCache sync.Map // map[string]*sign keyed by Language() + "\x00" + label

func cachedMenuSign(label string) *sign {
	key := Language() + "\x00" + label
	if v, ok := menuSignCache.Load(key); ok {
		return v.(*sign)
	}
	found := actSign(label)
	menuSignCache.Store(key, found)
	return found
}

// Menu is widgets.Menu with a sign before each command that says what it does. What is on or off has its
// mark there instead. On browser builds the inside of the menu (signs, a11y menu, popup) is built
// only once the trigger is activated, keeping closed row/tile menus cheap.
func Menu(ctx context.Context, o widgets.MenuOpts) h.Node {
	items := o.Items
	return lazyMenu(ctx, o, func(context.Context) []widgets.MenuEntry { return items }, stopgap.OpenMenuSupported)
}

// afterMenuPaint is a variable for the tests.
var afterMenuPaint = stopgap.AfterFirstPaint

func lazyMenu(ctx context.Context, o widgets.MenuOpts, buildItems func(context.Context) []widgets.MenuEntry, deferOpen bool) h.Node {
	o.ID = o.ElementID(ctx, "menu")
	if !deferOpen {
		o.Items = menuSigns(ctx, buildItems(ctx))
		return widgets.Menu(ctx, o)
	}
	// The tap shows at once that the button is open. Building the menu and finding its place takes long on a
	// large page, so that follows when the browser has painted the button.
	pressed, opened := rx.New(false), rx.New(false)
	var pending atomic.Value
	pending.Store("")
	activate := func(key string) {
		pending.Store(key)
		if pressed.Peek() {
			return
		}
		pressed.Set(true)
		afterMenuPaint(ctx, func() { opened.Set(true) })
	}
	return h.IfElse(opened.Get,
		func(ctx context.Context) h.Node {
			opts := o
			opts.Items = menuSigns(ctx, buildItems(ctx))
			ref := &h.ElRef{}
			return h.Span(menuFitStyle.Sheet(), h.Ref(ref), h.OnMount(func(ctx context.Context, _ *h.ElRef) {
				key, _ := pending.Load().(string)
				rx.AfterCommit(ctx, func() { stopgap.OpenMenu(ref, key) })
			}), widgets.Menu(ctx, opts))
		},
		func(ctx context.Context) h.Node {
			return closedMenuButton(ctx, o, pressed.Get, activate)
		})
}

func closedMenuButton(ctx context.Context, o widgets.MenuOpts, pressed rx.Getter[bool], activate func(key string)) h.Node {
	id := o.ID
	attrs := append(slices.Clone(o.Attrs),
		h.Aria("haspopup", "menu"),
		h.BindAttr("aria-expanded", func(t *rx.Track) string { return strconv.FormatBool(pressed(t)) }),
		h.Data("menu", id),
		h.OnClick(func(e h.Event) {
			e.PreventDefault()
			activate("click")
		}),
		h.OnKeyDown(func(e h.Event) {
			if e.CtrlKey() || e.MetaKey() || e.AltKey() {
				return
			}
			switch e.Key() {
			case "Enter", " ", "ArrowDown":
				e.PreventDefault()
				activate("ArrowDown")
			case "ArrowUp":
				e.PreventDefault()
				activate("ArrowUp")
			}
		}),
	)
	btn := kit.ButtonOpts{
		Common: kit.Common{
			ID: o.TriggerID, Size: o.Size, SizeFn: o.SizeFn, Disabled: o.Disabled,
			AriaLabel: o.AriaLabel, Motion: o.Motion, Attrs: attrs,
		},
		Label: o.Label, Icon: o.Icon, Leading: o.Leading, IconOnly: o.IconOnly, Variant: o.Variant,
	}
	if o.Icon == "" && o.Leading == nil && !o.NoCaret && !o.IconOnly {
		btn.Icon, btn.IconPos = "\u25be", kit.IconEnd
	}
	return o.Themed(h.Span(menuFitStyle.Sheet(), h.ID(id), o.SizeAttr(), kit.Button(ctx, btn)), false)
}

// menuSigns leaves a menu without commands that have a sign as it is, such as one that only sorts.
func menuSigns(ctx context.Context, entries []widgets.MenuEntry) []widgets.MenuEntry {
	marks := make([]*sign, len(entries))
	some := false
	for i, e := range entries {
		if !e.Separator && !e.Heading && !e.Radio && len(e.Children) == 0 {
			marks[i] = cachedMenuSign(e.Label.Resolve(ctx))
			some = some || marks[i] != nil
		}
	}
	if !some {
		return entries
	}
	out := slices.Clone(entries)
	for i, e := range out {
		switch {
		case e.Separator || e.Heading || e.Radio:
		case len(e.Children) > 0:
			// Such an entry takes only a letter. The space keeps its name at the edge of the others.
			out[i].Icon = "\u00a0"
		case e.Checked != nil:
			// While checked, keep the leading slot for the widget's checkmark so the on state stays visible.
			if mark := marks[i]; mark != nil {
				checked := e.Checked
				out[i].Attrs = append(slices.Clone(e.Attrs), h.Data("glyph-host", ""), h.If(func(t *rx.Track) bool { return !checked(t) }, func(ctx context.Context) h.Node {
					return h.Span(entrySignStyle.Sheet(), h.Data("entry-sign", ""), h.Aria("hidden", "true"), mark.draw(ctx, glyph.AnimSpecial, glyph.OnHover))
				}))
			}
		default:
			mark := marks[i]
			var node h.Node = h.Fragment()
			if mark != nil {
				node = mark.draw(ctx, glyph.AnimSpecial, glyph.OnHover)
			}
			out[i].Attrs = append(slices.Clone(e.Attrs), h.Data("glyph-host", ""), h.Span(entrySignStyle.Sheet(), h.Data("entry-sign", ""), h.Aria("hidden", "true"), node))
		}
	}
	return out
}

// menuSignRules close the gap where a menu with marks keeps an empty place for one beside the sign,
// and draw the Smart+ plus on the glyph of an entry marked with SmartEntry.
func menuSignRules() []css.GlobalRule {
	return []css.GlobalRule{
		css.Global(css.LayerWhen, `[data-entry-sign] + span:empty`, css.Decls("display: none")),
		// A long entry goes on in the next line on a phone. The widget cuts it off at the edge of the menu
		// (monstercameron/GoWebFrameWidgets#373).
		css.GlobalMedia(css.LayerWhen, ds.BelowMD, `[role="menu"]`, css.Decls("inline-size: max-content")),
		css.GlobalMedia(css.LayerWhen, ds.BelowMD, `[role="menu"] > [role^="menuitem"]`, css.Decls("white-space: normal; overflow-wrap: anywhere")),
		css.Global(css.LayerWhen, `[role="menuitem"][data-smart="true"] [data-entry-sign]`, css.Decls("position: relative")),
		css.Global(css.LayerWhen, `[role="menuitem"][data-smart="true"] [data-entry-sign]::after`, css.Decls(
			`content: "+" / ""; position: absolute; inset-block-start: calc(-0.5 * var(--fw-space-xs)); inset-inline-end: calc(-0.5 * var(--fw-space-xs)); `+
				`display: grid; place-items: center; inline-size: var(--fw-space-sm); block-size: var(--fw-space-sm); border: var(--fw-border-width) solid currentColor; border-radius: 50%; `+
				`background: var(--fw-surface); color: inherit; font-size: var(--fw-text-xs); font-weight: var(--fw-weight-bold); line-height: 1; pointer-events: none`)),
	}
}
