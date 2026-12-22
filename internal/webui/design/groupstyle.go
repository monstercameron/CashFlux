// SPDX-License-Identifier: MIT

package design

import (
	"github.com/monstercameron/GoWebFrameWerks/css"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// A group takes part in the grid of its list, so that sums stand above the figures they add up.
const inListGrid = "display: grid; grid-column: 1 / -1; grid-template-columns: subgrid"

var (
	groupStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("border-block-start: var(--fw-line-subtle)"),
			css.AttrSel(`[data-first="true"]`, css.Decls("border-block-start: none")),
			css.Container(wideList, css.Decls(inListGrid)))
	}}
	groupRowsStyle = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Container(wideList, css.Decls(inListGrid))) }}
	groupHeadStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; "+rowColumns+"; align-items: baseline; padding: var(--fw-space-md) var(--row-inset) var(--fw-space-2xs); font-size: var(--fw-text-base); line-height: var(--fw-leading-normal)"),
			css.AttrSel(`[data-alone="true"]`, css.Decls("padding-block-end: var(--fw-space-md)")),
			css.Container(wideList, css.Decls("grid-column: 1 / -1; grid-template-columns: subgrid")))
	}}
	// The type of the answer and the page title, so that a heading is not taken for a record.
	groupTitle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-column: var(--title-column, 1) / 4; margin: 0; min-width: 0; overflow-wrap: anywhere; font-family: var(--fw-font-display); font-size: var(--fw-text-lg); font-weight: var(--fw-weight-semibold); line-height: var(--fw-leading-tight); color: var(--fw-fg-soft); outline: none"),
			css.FocusVisible(css.Decls("outline: var(--fw-line-focus)")))
	}}
	groupCountStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin-inline-start: var(--fw-space-2xs); font-weight: var(--fw-weight-regular); font-variant-numeric: tabular-nums lining-nums; color: var(--fw-muted)"))
	}}
	// The chevron stands in the margin, so that the title lines up with the ones that do not fold.
	foldButtonLook = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: inline-flex; align-items: center; margin: 0; padding: 0; border: none; border-radius: var(--fw-radius-sm); background: none; font: inherit; color: inherit; text-align: start; cursor: pointer; --turn: 0deg"),
			css.AttrSel(`[aria-expanded="true"]`, css.Decls("--turn: 90deg")), ds.FocusRing, ds.Touch())
	}}
	foldLabel = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; align-items: start; gap: var(--fw-space-xs)"))
	}}
	// It stands beside the first line of a title that wraps.
	chevronStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: inline-flex; align-items: center; height: calc(var(--fw-text-lg) * var(--fw-leading-tight)); font-size: var(--fw-text-base); color: var(--fw-muted)"),
			css.Transform("rotate(var(--turn))"),
			css.Media("(prefers-reduced-motion: no-preference)", css.Transition("transform var(--fw-duration-fast) var(--fw-ease)")))
	}}
	groupActionStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-column: 1 / -1; grid-row: 3; justify-self: end; margin-inline-end: calc(-1 * var(--fw-space-sm)); "+onFirstLine),
			css.AttrSel(`[data-beside="true"]`, css.Decls("grid-column: 4 / -1; grid-row: 1")),
			css.Container(wideList, css.Decls("grid-column: 5 / -1; grid-row: 1")))
	}}
	groupMoreStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-column: 1 / -1; padding: 0 calc(var(--row-inset) - var(--fw-space-sm)) var(--fw-space-xs)"))
	}}
)
