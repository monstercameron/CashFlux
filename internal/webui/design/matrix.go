// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// FullMatrix wraps a widgets.MatrixTable so all rows show at full height with only horizontal
// scrolling (keeping the first column sticky), compact period columns, danger details in red
// without the circled cross glyph, and the current period scrolled into view on mount.
// Works around monstercameron/GoWebFrameWidgets#327.
func FullMatrix(ctx context.Context, draw func(context.Context) h.Node) h.Node {
	return h.Div(h.Data("matrix", "full"), h.OnMount(func(ctx context.Context, el *h.ElRef) {
		scrollToCurrent := func() {
			if head := el.Find(`[role="columnheader"][data-current="true"]`); head.IsConnected() {
				head.ScrollIntoView(h.ScrollOpts{Behavior: "instant", Inline: "end", Block: "nearest"})
			}
		}
		rx.AfterCommit(ctx, scrollToCurrent)
		afterDrawerFirstPaint(ctx, scrollToCurrent)
	}), draw(ctx))
}

func matrixRules() []css.GlobalRule {
	const (
		root   = `[data-matrix="full"]`
		grid   = root + ` [role="grid"]`
		danger = root + ` [role="gridcell"][data-tone="danger"]`
	)
	return []css.GlobalRule{
		css.Global(css.LayerWhen, grid, css.Decls("--fw-size-col-cell: 6.5rem; max-height: none; overflow-x: auto; overflow-y: visible"), css.RawDecl("scroll-padding-inline-start", "var(--fw-size-col-name-min)"), css.RawDecl("scroll-snap-type", "x proximity")),
		// Slightly tighter cell side padding keeps "$2,850 over" on one line inside 6.5rem columns.
		css.Global(css.LayerWhen, root+` :is([role="columnheader"], [role="gridcell"]):not([data-rowhead="true"])`, css.Decls("padding-inline: var(--fw-space-xs)")),
		// Align horizontal scrolling cleanly on period column boundaries.
		css.Global(css.LayerWhen, root+` [role="columnheader"]:not([data-rowhead="true"])`, css.RawDecl("scroll-snap-align", "start")),
		// Danger cells in a budget year matrix say "over" in red; hide the circled cross that reads like delete.
		css.Global(css.LayerWhen, danger+` > div > div > span[aria-hidden="true"]:first-child`, css.Decls("display: none")),
		css.Global(css.LayerWhen, danger+` > div > span:last-child`, css.Decls("color: var(--fw-signal); font-weight: var(--fw-weight-medium); white-space: nowrap")),
		// Keep the sticky first column clearly separated from horizontally scrolled months.
		css.Global(css.LayerWhen, root+` [data-rowhead="true"]`, css.Decls("border-inline-end: var(--fw-line-subtle); box-shadow: var(--fw-space-2xs) 0 var(--fw-space-xs) calc(-1 * var(--fw-space-2xs)) color-mix(in srgb, var(--fw-scrim) 20%, transparent)")),
		// Make the current month heading easy to spot alongside the accent tint.
		css.Global(css.LayerWhen, root+` [role="columnheader"][data-current="true"]`, css.Decls("font-weight: var(--fw-weight-semibold); color: var(--fw-fg); box-shadow: inset 0 calc(-1 * var(--fw-border-width-strong)) 0 var(--fw-blue)")),
		// Keep the current month column dark in High Contrast so --fw-signal over labels keep >= 4.5:1 contrast.
		css.Global(css.LayerWhen, `[data-theme="contrast"] `+root+` :is([role="columnheader"], [role="gridcell"])[data-current="true"]`, css.Decls("background: var(--fw-surface)")),
	}
}
