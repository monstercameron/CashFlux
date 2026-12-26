// SPDX-License-Identifier: MIT

package design

import (
	"github.com/monstercameron/GoWebFrameWerks/css"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// tileLines puts the parts of a tile below each other.
const tileLines = `grid-template: "head" auto "says" auto "body" 1fr / minmax(0, 1fr)`

var (
	atSplit = "(min-width: " + ds.Value("--fw-bp-split") + ")"

	arrangerStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-lg)"))
	}}
	arrangerEnd = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-xs)"))
	}}

	boardStyle = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("container-type: inline-size")) }}
	// One column, then two by the window, then four when the board itself has the room: beside the
	// list of pages a window says little about that. With columns a row is one pixel high, so that a
	// tile takes as many as it needs and leaves the rest to the tile below it.
	boardGrid = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-lg); margin: 0; padding: 0; list-style: none"),
			css.Media(atSplit, css.Decls("grid-template-columns: repeat(2, minmax(0, 1fr)); grid-auto-rows: minmax(1px, auto); grid-auto-flow: dense; align-content: start; row-gap: 0; margin-block-end: calc(-1 * var(--fw-space-lg))"),
				css.Container("(min-width: 60rem)", css.Decls("grid-template-columns: repeat(4, minmax(0, 1fr))"))))
	}}
	boardItem = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("min-width: 0"),
			css.Media(atSplit, css.Decls("grid-column: var(--of-2); grid-row: span var(--height); align-self: start; --free: var(--free-2)"),
				css.Container("(min-width: 60rem)", css.Decls("grid-column: var(--of-4); --free: var(--free-4)"))))
	}}
	// The panel reaches into what is free below it. The margin takes that back, so that the measured
	// height of the tile stays the one of what is in it.
	tilePanel = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; padding-block-end: var(--free, 0px); margin-block-end: calc(-1 * var(--free, 0px))"))
	}}
	// The space below a tile belongs to it, because the board has none between its rows.
	tileSpace = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Media(atSplit, css.After(css.Decls(`content: ""; display: block; height: var(--fw-space-lg)`))))
	}}
	tileStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls(`display: grid; `+tileLines+`; align-items: baseline; gap: var(--fw-space-xs) var(--fw-space-md); font-size: var(--fw-text-base); line-height: var(--fw-leading-normal)`),
			css.Media("not all and "+atSplit, css.AttrSel(`[data-size="small"]`, css.Decls(`--head: contents; grid-template: "title says" auto "body link" auto / minmax(0, 1fr) fit-content(60%)`),
				// Stack small board tiles below 18rem so long labels never split mid-word.
				css.Container("(max-width: 18rem)", css.Decls("--head: flex; "+tileLines)))),
			// The dots have the end of the first line, so that everything else goes below it.
			css.AttrSel(`[data-menu="true"]`, css.Decls("--head: flex; --head-end: calc(var(--fw-control-icon-sm) + var(--fw-space-xs)); "+tileLines),
				// Only the dots themselves are kept free there, so that the title has room for a word.
				css.Container(slimList, css.Decls("--head-end: calc(var(--fw-control-icon-sm) - var(--fw-space-xs))"))),
			css.AttrSel(`[data-opens="true"]`, css.Decls("--body-cursor: pointer")))
	}}
	// The link goes below the title when that would not have room for its longest word. In a small tile
	// on a phone both have places of their own.
	tileHead = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-area: head; display: var(--head, flex); flex-wrap: wrap; align-items: baseline; gap: var(--fw-space-2xs) var(--fw-space-md); min-width: 0; padding-inline-end: var(--head-end, 0px)"))
	}}
	tileMenu = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; z-index: 2; grid-area: head; justify-self: end; margin-inline-end: calc(-1 * var(--fw-space-xs)); "+onFirstLine), css.Media(ds.Coarse, css.Decls(onFirstLineTouch)))
	}}
	// The link in the title covers the panel, below what is in the tile. A press there goes the same way,
	// see opensTile.
	tileCover = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("border-radius: var(--fw-radius-sm); color: inherit; text-decoration: none"),
			css.Media("(hover: hover)", css.Hover(css.Decls("text-decoration: underline; text-underline-offset: var(--fw-size-underline-offset)"))),
			ds.FocusRing, css.After(css.Decls(`content: ""; position: absolute; inset: 0`)))
	}}
	tileTitle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-area: title; flex: 1 1 min-content; margin: 0; min-width: 0; overflow-wrap: break-word; font-family: var(--fw-font-display); font-size: var(--fw-text-lg); font-weight: var(--fw-weight-semibold); line-height: var(--fw-leading-tight); color: var(--fw-fg)"), dividedHeading("var(--fw-text-lg)"))
	}}
	tileLink = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; z-index: 1; grid-area: link; justify-self: end; min-width: 0; overflow-wrap: break-word"),
			// There it has a line of its own, which goes on below the dots.
			css.Container(slimList, css.Decls("flex: 1 1 100%; margin-inline-end: calc(-1 * var(--head-end, 0px))")))
	}}
	tileSays = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-area: says; margin: 0; max-width: 60ch; text-wrap: pretty; font-size: var(--fw-text-body); color: var(--fw-fg)"))
	}}
	tileText    = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("margin: 0; max-width: 60ch; text-wrap: pretty")) }}
	tileButtons = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; gap: var(--fw-space-xs); margin-block-start: var(--fw-space-2xs)"))
	}}
	tileBody = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; grid-area: body; cursor: var(--body-cursor, auto); display: grid; grid-template-columns: minmax(0, 1fr); justify-items: stretch; align-self: start; gap: var(--fw-space-xs); min-width: 0"),
			// What does not fit goes to a second column, which is out of sight. A row goes there as a whole.
			css.Media("not all and "+atSplit, css.AttrSel(`[data-short="true"]`, css.Decls("display: block; column-count: 1; column-fill: auto; max-height: 20rem; overflow: clip"))))
	}}
	tileRoom = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("height: var(--room)")) }}
	// Not a grid: the title names columns of a list, and those would add their gaps beside the board.
	titledBoard = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-direction: column; gap: var(--fw-space-sm); min-width: 0"))
	}}
)

// chartTileRules reserve the post-ResizeObserver height of GoWebFrameWidgets charts inside tiles
// (charts/env.go: min(base, max(w*0.75, base*0.6))) so charts do not jump +118 px after mount.
func chartTileRules() []css.GlobalRule {
	return []css.GlobalRule{
		css.Global(css.LayerWhen, `[data-tile] figure`, css.Decls("container-type: inline-size")),
		css.Global(css.LayerWhen, `[data-tile] figure > [id$="-plot"][role="group"]`, css.Decls("min-block-size: min(var(--fw-chart-height-md), max(75cqi, calc(var(--fw-chart-height-md) * 0.6)))")),
		css.Global(css.LayerWhen, `[data-tile] figure[data-size="sm"] > [id$="-plot"][role="group"]`, css.Decls("min-block-size: min(var(--fw-chart-height-sm), max(75cqi, calc(var(--fw-chart-height-sm) * 0.6)))")),
		css.Global(css.LayerWhen, `[data-tile] figure[data-size="lg"] > [id$="-plot"][role="group"]`, css.Decls("min-block-size: min(var(--fw-chart-height-lg), max(75cqi, calc(var(--fw-chart-height-lg) * 0.6)))")),
	}
}
