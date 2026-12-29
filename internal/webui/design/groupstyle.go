// SPDX-License-Identifier: MIT

package design

import (
	"fmt"

	"github.com/monstercameron/GoWebFrameWerks/css"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// A group takes part in the grid of its list, so that sums stand above the figures they add up.
const inListGrid = "display: grid; grid-column: 1 / -1; grid-template-columns: subgrid"

// dividedHeading keeps the words of a heading whole where there is little room, like slimTitle in a row,
// and divides those that are still too long with a hyphen. size is that of the heading elsewhere.
func dividedHeading(size string) css.Rule {
	return css.Container(slimList, css.Decls("hyphens: auto; "+fmt.Sprintf(slimTitle, size)), css.RawDecl("hyphenate-limit-chars", "8 3 3"))
}

var (
	groupStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("border-block-start: var(--fw-line-subtle)"),
			css.AttrSel(`[data-first="true"]`, css.Decls("border-block-start: none")),
			css.Container(wideList, css.Decls(inListGrid)))
	}}
	groupRowsStyle = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Container(wideList, css.Decls(inListGrid))) }}
	groupHeadStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; "+rowColumns+"; align-items: baseline; padding: var(--head-pad, var(--fw-space-md)) var(--row-inset) var(--fw-space-2xs); font-size: var(--fw-text-base); line-height: var(--fw-leading-normal)"),
			css.AttrSel(`[data-alone="true"]`, css.Decls("padding-block-end: var(--fw-space-md)")),
			css.Container(narrowList, css.Decls("--moved: 1")),
			css.Container(slimList, css.Decls("--moved: 1")),
			css.Container(wideList, css.Decls("grid-column: 1 / -1; grid-template-columns: subgrid")))
	}}
	// The type of the answer and the page title, so that a heading is not taken for a record.
	groupTitle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-column: var(--title-column, 1) / 4; margin: 0; min-width: 0; overflow-wrap: anywhere; font-family: var(--fw-font-display); font-size: var(--group-size, var(--fw-text-lg)); font-weight: var(--fw-weight-semibold); line-height: var(--fw-leading-tight); color: var(--fw-fg-soft); outline: none"),
			dividedHeading("var(--group-size, var(--fw-text-lg))"),
			css.FocusVisible(css.Decls("outline: var(--fw-line-focus)")))
	}}
	groupCountStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin-inline-start: var(--fw-space-2xs); font-weight: var(--fw-weight-regular); font-variant-numeric: tabular-nums lining-nums; color: var(--fw-muted)"))
	}}
	// The chevron stands in the margin, so that the title lines up with the ones that do not fold. The
	// padding is as large as the margin takes away, so that a title of several lines keeps its height.
	foldButtonLook = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: inline-flex; align-items: center; min-block-size: var(--fw-space-lg); max-inline-size: 100%; box-sizing: border-box; margin: calc(-1 * var(--fw-space-2xs)) 0; padding: var(--fw-space-2xs) 0; border: none; border-radius: var(--fw-radius-sm); background: none; font: inherit; color: inherit; text-align: start; cursor: pointer; --turn: 0deg"),
			css.AttrSel(`[aria-expanded="true"]`, css.Decls("--turn: 90deg")), ds.FocusRing, ds.Touch())
	}}
	foldLabel = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; align-items: start; gap: var(--fw-space-xs); min-width: 0"))
	}}
	// The sum of the group stands on the line of the words, not on the foot of the chevron. A name in one long
	// word breaks, so that it does not make the page wider than the phone.
	foldWords = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("align-self: baseline; min-width: 0")) }}
	// It stands beside the first line of a title that wraps.
	chevronStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: inline-flex; align-items: center; height: calc(var(--group-size, var(--fw-text-lg)) * var(--fw-leading-tight)); font-size: var(--fw-text-base); color: var(--fw-muted)"),
			css.Transform("rotate(var(--turn))"),
			css.Media("(prefers-reduced-motion: no-preference)", css.Transition("transform var(--fw-duration-fast) var(--fw-ease)")))
	}}
	// In a narrow list the title and the button are items of the heading's grid.
	groupTopStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: contents"),
			css.Container(wideList, css.Decls("display: flex; align-items: baseline; justify-content: space-between; gap: var(--fw-space-md); grid-column: var(--title-column, 1) / 4; grid-row: 1; min-width: 0")),
			css.AttrSel(`[data-beside="true"]`, css.Container(wideList, css.Decls("grid-column-end: -1"))))
	}}
	groupActionStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-column: 1 / -1; grid-row: calc(3 + var(--moved, 0)); justify-self: end; flex: none; "+onFirstLine), wordsAtEdge,
			css.AttrSel(`[data-beside="true"]`, css.Decls("grid-column: 4 / -1; grid-row: 1"),
				css.Container(slimList, css.Decls("grid-column: 1 / -1; grid-row: 4; margin-block: var(--fw-space-2xs) 0"))),
			// Below the sum of a narrow list it needs room of its own.
			css.AttrSel(`[data-beside="false"]`, css.Decls("margin-block: var(--fw-space-2xs) 0"),
				css.Container(wideList, css.Decls("margin-inline-end: 0; "+onFirstLine))))
	}}
	groupMoreStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-column: 1 / -1; padding: 0 var(--row-inset) var(--fw-space-xs)"),
			css.AttrSel(`[data-bare="true"]`, css.Decls("padding-inline: calc(var(--row-inset) - var(--fw-space-sm))")))
	}}
	// The words of the button start where the titles start. It is a line of the list like a row.
	rowsMoreStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-column: 1 / -1; padding: var(--fw-space-2xs) var(--row-inset); border-block-start: var(--fw-line-subtle)"))
	}}
	// The space around the words hangs out, also where the list has no space at its edge.
	moreButtonStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin-inline-start: calc(-1 * var(--fw-space-sm))"))
	}}
)
