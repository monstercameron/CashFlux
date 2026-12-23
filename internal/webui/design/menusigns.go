// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// As wide as the place where a menu marks what is chosen, so that all names begin at the same edge.
var entrySignStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("display: inline-flex; flex: none; justify-content: center; inline-size: var(--fw-text-lg)"))
}}

// Menu is widgets.Menu with a sign before each command that says what it does. What is on or off has its
// mark there instead.
func Menu(ctx context.Context, o widgets.MenuOpts) h.Node {
	o.Items = menuSigns(ctx, o.Items)
	return widgets.Menu(ctx, o)
}

// menuSigns leaves a menu without commands that have a sign as it is, such as one that only sorts.
func menuSigns(ctx context.Context, entries []widgets.MenuEntry) []widgets.MenuEntry {
	marks := make([]func(context.Context) h.Node, len(entries))
	some := false
	for i, e := range entries {
		if e.Checked == nil && !e.Separator && !e.Heading && len(e.Children) == 0 {
			marks[i] = signFor(ctx, e.Label)
			some = some || marks[i] != nil
		}
	}
	if !some {
		return entries
	}
	out := slices.Clone(entries)
	for i, e := range out {
		switch {
		case e.Checked != nil || e.Separator || e.Heading:
		case len(e.Children) > 0:
			// Such an entry takes only a letter. The space keeps its name at the edge of the others.
			out[i].Icon = "\u00a0"
		default:
			sign := h.Fragment()
			if marks[i] != nil {
				sign = marks[i](ctx)
			}
			out[i].Attrs = append(slices.Clone(e.Attrs), h.Data("glyph-host", ""), h.Span(entrySignStyle.Sheet(), h.Data("entry-sign", ""), h.Aria("hidden", "true"), sign))
		}
	}
	return out
}

// menuSignRules close the gap where a menu with marks keeps an empty place for one beside the sign.
func menuSignRules() []css.GlobalRule {
	return []css.GlobalRule{css.Global(css.LayerWhen, `[data-entry-sign] + span:empty`, css.Decls("display: none"))}
}
