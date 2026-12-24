// SPDX-License-Identifier: MIT

package design

import (
	"github.com/monstercameron/GoWebFrameWerks/css"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

var (
	rowLabelStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("font-weight: var(--fw-weight-semibold); cursor: pointer; user-select: none"), css.After(css.Decls(`content: ""; position: absolute; inset: 0`)))
	}}
	// On a phone the bar is fixed over the bottom bar, and barPlace holds the end of the page clear
	// of it. Elsewhere it stays in sight until the list ends.
	barPlace = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("min-height: 3rem"),
			css.Media(ds.AtMD, css.Decls("position: sticky; bottom: var(--fw-space-md); z-index: var(--fw-z-sticky); min-height: 0")))
	}}
	barStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: auto auto 1fr; align-items: center; gap: var(--fw-space-xs); padding: var(--fw-space-xs) var(--fw-space-md); background: var(--fw-surface-elev); color: var(--fw-fg); font-size: var(--fw-text-base)"),
			css.Media(ds.BelowMD, css.Decls("position: fixed; inset-inline: 0; bottom: 0; z-index: calc(var(--fw-z-sticky) + 1); padding-block-end: calc(var(--fw-space-sm) + env(safe-area-inset-bottom)); border-block-start: var(--fw-line-subtle); box-shadow: var(--fw-shadow-md)")),
			css.Media(ds.AtMD, css.Decls("grid-template-columns: auto auto 1fr auto; border: var(--fw-line-subtle); border-radius: var(--fw-radius-md); box-shadow: var(--fw-shadow-md)")))
	}}
	barCount = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("font-weight: var(--fw-weight-semibold); font-variant-numeric: tabular-nums lining-nums"))
	}}
	barSays = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; align-items: baseline; gap: 0 var(--fw-space-sm); min-width: 0"))
	}}
	barSum = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("color: var(--fw-fg-soft); font-variant-numeric: tabular-nums lining-nums"))
	}}
	barActions = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-column: 1 / -1; grid-row: 2; display: flex; flex-wrap: wrap; gap: var(--fw-space-xs)"),
			css.Media(ds.AtMD, css.Decls("grid-column: 3; grid-row: 1; justify-content: end")))
	}}
	barClose = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-column: 3; grid-row: 1; justify-self: end; margin-inline-end: calc(-1 * var(--fw-space-xs))"),
			css.Media(ds.AtMD, css.Decls("grid-column: 4")))
	}}
)
