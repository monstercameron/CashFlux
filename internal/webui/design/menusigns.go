// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"sync"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
	"github.com/monstercameron/GoWebFrameWidgets/widgets/glyph"
)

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
// mark there instead.
func Menu(ctx context.Context, o widgets.MenuOpts) h.Node {
	o.Items = menuSigns(ctx, o.Items)
	return widgets.Menu(ctx, o)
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
			out[i].Attrs = append(slices.Clone(e.Attrs), h.Data("glyph-host", ""), h.If(rx.Const(true), func(ctx context.Context) h.Node {
				node := h.Fragment()
				if mark != nil {
					node = mark.draw(ctx, glyph.AnimSpecial, glyph.OnHover)
				}
				return h.Span(entrySignStyle.Sheet(), h.Data("entry-sign", ""), h.Aria("hidden", "true"), node)
			}))
		}
	}
	return out
}

// menuSignRules close the gap where a menu with marks keeps an empty place for one beside the sign,
// and draw the Smart+ plus on the glyph of an entry marked with SmartEntry.
func menuSignRules() []css.GlobalRule {
	return []css.GlobalRule{
		css.Global(css.LayerWhen, `[data-entry-sign] + span:empty`, css.Decls("display: none")),
		css.Global(css.LayerWhen, `[role="menuitem"][data-smart="true"] [data-entry-sign]`, css.Decls("position: relative")),
		css.Global(css.LayerWhen, `[role="menuitem"][data-smart="true"] [data-entry-sign]::after`, css.Decls(
			`content: "+" / ""; position: absolute; inset-block-start: calc(-0.5 * var(--fw-space-xs)); inset-inline-end: calc(-0.5 * var(--fw-space-xs)); `+
				`display: grid; place-items: center; inline-size: var(--fw-space-sm); block-size: var(--fw-space-sm); border: var(--fw-border-width) solid currentColor; border-radius: 50%; `+
				`background: var(--fw-surface); color: inherit; font-size: var(--fw-text-xs); font-weight: var(--fw-weight-bold); line-height: 1; pointer-events: none`)),
	}
}
