// SPDX-License-Identifier: MIT

package design

import (
	"github.com/monstercameron/GoWebFrameWerks/css"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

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
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-md); margin: 0; padding: 0; list-style: none"),
			css.Media(atSplit, css.Decls("grid-template-columns: repeat(2, minmax(0, 1fr)); grid-auto-rows: minmax(1px, auto); grid-auto-flow: dense; align-content: start; row-gap: 0; margin-block-end: calc(-1 * var(--fw-space-md))"),
				css.Container("(min-width: 60rem)", css.Decls("grid-template-columns: repeat(4, minmax(0, 1fr))"))))
	}}
	boardItem = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("min-width: 0"),
			css.Media(atSplit, css.Decls("grid-column: var(--of-2); grid-row: span var(--height); align-self: start"),
				css.Container("(min-width: 60rem)", css.Decls("grid-column: var(--of-4)"))))
	}}
	// The space below a tile belongs to it, because the board has none between its rows.
	tileSpace = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Media(atSplit, css.After(css.Decls(`content: ""; display: block; height: var(--fw-space-md)`))))
	}}
	tileStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls(`display: grid; grid-template: "title link" auto "says says" auto "body body" 1fr / minmax(0, 1fr) auto; align-items: baseline; gap: var(--fw-space-xs) var(--fw-space-md); font-size: var(--fw-text-base); line-height: var(--fw-leading-normal)`),
			css.Media("not all and "+atSplit, css.AttrSel(`[data-size="small"]`, css.Decls(`grid-template: "title says" auto "body link" auto / minmax(0, 1fr) auto`))))
	}}
	tileTitle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-area: title; margin: 0; min-width: 0; overflow-wrap: anywhere; font-family: var(--fw-font-display); font-size: var(--fw-text-lg); font-weight: var(--fw-weight-semibold); line-height: var(--fw-leading-tight); color: var(--fw-fg-soft)"))
	}}
	tileLink = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("grid-area: link; justify-self: end")) }}
	tileSays = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-area: says; margin: 0; max-width: 60ch; text-wrap: pretty; font-size: var(--fw-text-body); color: var(--fw-fg)"))
	}}
	tileText    = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("margin: 0; max-width: 60ch; text-wrap: pretty")) }}
	tileButtons = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; gap: var(--fw-space-xs); margin-block-start: var(--fw-space-2xs)"))
	}}
	tileBody = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-area: body; display: grid; grid-template-columns: minmax(0, 1fr); justify-items: stretch; align-self: start; gap: var(--fw-space-xs); min-width: 0"))
	}}
)
