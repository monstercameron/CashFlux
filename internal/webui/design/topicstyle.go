// SPDX-License-Identifier: MIT

package design

import (
	"github.com/monstercameron/GoWebFrameWerks/css"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// The index is a list of rows on a phone and a quiet column of links beside the topic elsewhere.
var (
	topicsStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); align-items: start; gap: var(--fw-space-lg)"),
			css.Media(ds.AtMD, css.Decls("grid-template-columns: minmax(0, 1fr) minmax(0, 3fr)")),
			css.Media("print", css.Decls("grid-template-columns: minmax(0, 1fr)")))
	}}
	aboveStyle = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("grid-column: 1 / -1")) }}
	topicStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-lg); min-width: 0"),
			css.Media(ds.AtMD, css.Decls("max-width: 48rem")),
			css.Media("print", css.Decls("max-width: none")))
	}}
	topicHeadStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; gap: var(--fw-space-2xs)"))
	}}
	topicTitleStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; font-family: var(--fw-font-display); font-size: var(--fw-text-lg); font-weight: var(--fw-weight-semibold); line-height: var(--fw-leading-tight); color: var(--fw-fg)"), ds.FocusRing)
	}}
	// The bar at the top of the window stays, so the index stops below it.
	indexStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-md); min-width: 0"),
			css.Media(ds.AtMD+" and (min-height: "+ds.Value("--fw-bp-short")+")", css.Decls("position: sticky; top: calc("+barHeight+" + var(--fw-space-md)); max-height: calc(var(--fw-size-viewport) - "+barHeight+" - 2 * var(--fw-space-md)); overflow-y: auto; padding: var(--fw-space-2xs)")))
	}}
	indexTitleStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0 0 var(--fw-space-2xs); font-size: var(--fw-text-sm); font-weight: var(--fw-weight-semibold); color: var(--fw-muted)"),
			css.Media(ds.AtMD, css.Decls("padding-inline: var(--fw-space-sm)")))
	}}
	indexListStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); margin: 0; padding: 0; list-style: none"),
			css.Media(ds.BelowMD, css.Decls("container-type: inline-size; overflow: hidden; background: var(--fw-surface); border: var(--fw-line-subtle); border-radius: var(--fw-radius-md)")))
	}}
	entryStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; align-items: center; gap: var(--fw-space-sm); box-sizing: border-box; min-height: var(--fw-touch-target); padding: var(--fw-space-xs) var(--fw-space-md); font-size: var(--fw-text-base); line-height: var(--fw-leading-tight); color: var(--fw-fg); text-decoration: none; border-block-start: var(--fw-line-subtle); margin-block-start: calc(-1 * var(--fw-border-width)); overflow-wrap: anywhere"),
			// With large letters the summary goes below the title, and the words use the edges.
			css.Container(slimList, css.Decls("display: grid; grid-template-columns: minmax(0, 1fr) auto; row-gap: 0; column-gap: var(--fw-space-2xs); padding-inline: var(--fw-space-sm)")),
			css.Media(ds.AtMD, css.Decls("min-height: 0; padding: var(--fw-space-xs) var(--fw-space-sm); color: var(--fw-fg-soft); border-block-start: none; margin-block-start: 0; border-inline-start: var(--fw-border-width-accent) solid transparent")),
			css.Media(forced, css.Decls("border-inline-start-color: Canvas")),
			css.Media("(hover: hover)", css.Hover(css.Decls("background: var(--fw-subtle-hover); color: var(--fw-fg)"))),
			css.AttrSel(`[aria-current="page"]`, css.Decls("color: var(--fw-fg); font-weight: var(--fw-weight-semibold); border-inline-start-color: var(--fw-bar-accent); background: var(--fw-surface)"), css.Media(forced, css.Decls("border-inline-start-color: Highlight"))),
			ds.FocusRing, css.Media(ds.BelowMD, css.FocusVisible(css.Decls("outline-offset: calc(-1 * var(--fw-space-2xs))"))), ds.Touch())
	}}
	entryTextStyle    = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("flex: 1 1 auto; min-width: 0; grid-column: 1")) }}
	entrySummaryStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append([]css.Rule{css.Decls("flex: 0 1 auto; text-align: end; font-size: var(--fw-text-md); color: var(--fw-muted)"),
			css.Container(slimList, css.Decls("grid-area: 2 / 1; text-align: start"))}, toneRules()...)...)
	}}
	entryMarkStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append([]css.Rule{css.Decls("display: inline-block; width: var(--fw-space-xs); height: var(--fw-space-xs); margin-inline-start: var(--fw-space-xs); border-radius: var(--fw-radius-full); vertical-align: middle; background: currentColor")}, toneRules()...)...)
	}}
	backStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: inline-flex; align-items: center; align-self: start; gap: var(--fw-space-2xs); min-height: var(--fw-touch-target); margin-block-end: calc(-1 * var(--fw-space-md)); border-radius: var(--fw-radius-sm); font-size: var(--fw-text-base); color: var(--fw-fg-soft); text-decoration: none"),
			css.Media("(hover: hover)", css.Hover(css.Decls("color: var(--fw-fg); text-decoration: underline"))), ds.FocusRing)
	}}
)
