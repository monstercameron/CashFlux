// SPDX-License-Identifier: MIT

package design

import (
	"github.com/monstercameron/GoWebFrameWerks/css"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// The signs of the menu, beside their words and alone. There is no token for the size of a sign that does not
// follow the text beside it.
const menuSign, menuSignSlim = "1.25rem", "1.5rem"

// Everything in the menu stands on one grid. Each line is as high as the search (--menu-tall), all signs
// stand below each other and below the mark of the app, and so do the words, and what is at the end.
var (
	menuStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("--menu-side: 0px; --menu-sign: "+menuSign+"; --menu-tall: var(--fw-control-icon-sm); --menu-entry: 0 var(--fw-space-xs); box-sizing: border-box; display: flex; flex-direction: column; gap: var(--fw-space-sm); flex: none; min-width: 0; color: var(--fw-fg)"),
			css.AttrSel(`[data-column="true"]`, css.Decls("--menu-side: var(--fw-space-sm); --menu-top: sticky; --menu-above: var(--fw-space-sm); --menu-ground: var(--fw-bg); --menu-edge: var(--fw-line-subtle); position: sticky; top: "+barHeight+"; align-self: flex-start; width: var(--fw-size-nav-rail); height: calc(var(--fw-size-viewport) - "+barHeight+"); overflow-y: auto; scroll-padding-top: var(--menu-top-room, 0px); scroll-padding-bottom: var(--menu-foot-room, 0px); padding: 0 var(--menu-side); border-inline-end: var(--fw-line-subtle)"),
				css.Media(ds.Short, css.Decls("position: static; height: auto"))),
			// In a drawer the search and the button at the end stay in sight as well. They also cover the inner
			// margin of the drawer, where the list would show above and below them.
			css.AttrSel(`[data-column="false"]`, css.Decls("--menu-top: sticky; --menu-spill: var(--fw-space-sm); --menu-ground: var(--fw-bg); --menu-edge: var(--fw-line-subtle)"),
				css.Media(ds.Short, css.Decls("--menu-top: static; --menu-spill: 0px"))),
			css.AttrSel(`[data-slim="true"]`, css.Decls("--menu-side: var(--fw-space-2xs); --menu-sign: "+menuSignSlim+"; --menu-way: column; --menu-place: center; --menu-entry: 0 var(--fw-border-width-accent) 0 0; --menu-gap: 0px; --menu-apart: 0px; --menu-branch: 0px; --menu-stem: 0px; --menu-tall: var(--fw-control-icon); scrollbar-width: none; --menu-words: none; width: var(--fw-size-nav-rail-slim); gap: var(--fw-space-xs)")),
			css.AttrSel(`[data-instant="true"]`, css.Decls("--menu-time: 0s")))
	}}
	// The search stays in sight above a long list.
	menuTopStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: var(--menu-top, static); inset-block-start: 0; z-index: 1; display: flex; flex-direction: var(--menu-way, row); align-items: center; gap: var(--menu-gap, var(--fw-space-2xs)); margin-inline: calc(-1 * var(--menu-side)); padding: var(--menu-above, 0px) var(--menu-side) var(--fw-space-sm); background: var(--menu-ground, transparent); border-block-end: var(--menu-edge, none); box-shadow: 0 calc(-1 * var(--menu-spill, 0px)) 0 var(--menu-ground, transparent)"))
	}}
	menuFieldStyle = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("position: relative; flex: 1; min-width: 0")) }}
	menuFindStyle  = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; z-index: 1; inset-block: 0; inset-inline-start: calc(var(--fw-border-width-accent) + var(--fw-space-xs)); display: inline-flex; align-items: center; color: var(--fw-muted); pointer-events: none"))
	}}
	menuGroupStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-direction: column; min-width: 0; margin-block-end: var(--menu-apart, var(--fw-space-xs))"),
			// Closed groups stand closer together, as the lines of one list.
			css.AttrSel(`[data-folded="true"]`, css.Decls("margin-block-end: calc(-1 * var(--fw-space-xs))")),
			css.AttrSel(`[data-hidden="true"]`, css.Decls("--menu-ink: var(--fw-muted); --menu-faint: 0.5")),
			css.AttrSel(`[data-shown="false"]`, css.Decls("display: none")))
	}}
	menuHeadStyle = ds.Lazy{Build: func() css.Sheet {
		// Its sign and the line beside its pages have the ink of its area, so that one sees what belongs
		// together.
		return css.Style(css.Decls("--turn: 0deg; box-sizing: border-box; display: flex; align-items: center; justify-content: var(--menu-place, flex-start); gap: var(--fw-space-sm); min-block-size: var(--menu-tall); margin: 0; padding: var(--menu-entry); border: 0 solid transparent; border-inline-start-width: var(--fw-border-width-accent); background: none; font: inherit; font-size: var(--fw-text-sm); font-weight: var(--fw-weight-semibold); text-align: start; color: var(--fw-fg); cursor: pointer"),
			css.AttrSel(`[aria-expanded="true"]`, css.Decls("--turn: 90deg")),
			css.Media("(hover: hover)", css.Hover(css.Decls("background: var(--fw-subtle-hover); color: var(--fw-fg)"))), ds.FocusRing, ds.Touch())
	}}
	menuWordsStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: var(--menu-words, block); flex: 1; min-width: 0"))
	}}
	menuArrowStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: var(--menu-words, inline-flex); flex: none; justify-content: center; inline-size: var(--menu-sign)"), css.Transform("rotate(var(--turn))"),
			css.Media("(prefers-reduced-motion: no-preference)", css.Transition("transform var(--menu-time, var(--fw-duration-fast)) var(--fw-ease)")))
	}}
	menuListStyle = ds.Lazy{Build: func() css.Sheet {
		// The pages hang on a line that comes from the middle of the sign above them.
		return css.Style(css.Decls("min-width: 0; margin: 0; margin-inline-start: var(--menu-branch, calc(var(--fw-border-width-accent) + var(--fw-space-xs) + var(--menu-sign) / 2)); padding: 0; border: 0 solid color-mix(in srgb, "+areaInk+" 75%, transparent); border-inline-start-width: var(--menu-stem, var(--fw-border-width)); list-style: none"),
			css.AttrSel(`[data-layout="tiles"]`, css.Decls("margin-inline-start: 0; border-inline-start-width: 0; display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--fw-space-2xs); --entry-way: column; --menu-place: center; --entry-gap: var(--fw-space-2xs); --entry-text: var(--fw-text-xs); --menu-entry: var(--fw-space-xs) var(--fw-space-2xs); --entry-align: center; --entry-grow: none; --menu-line: grid; --menu-gone: none; --entry-bar: 0px; --entry-round: var(--fw-radius-sm); --entry-edge: inset 0 0 0 var(--fw-border-width) var(--fw-border)")),
			css.AttrSel(`[data-layout="signs"]`, css.Decls("margin-inline-start: 0; border-inline-start-width: 0; display: grid; grid-template-columns: repeat(6, minmax(0, 1fr)); --menu-place: center; --menu-gone: none; --menu-entry: 0; --entry-bar: 0px; --entry-round: var(--fw-radius-sm)")))
	}}
	// An entry that is not shown folds to nothing. Then it cannot have the focus and is not read out.
	menuLineStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); grid-template-rows: 1fr"),
			css.AttrSel(`[data-hidden="true"]`, css.Decls("--menu-ink: var(--fw-muted); --menu-faint: 0.5")),
			css.AttrSel(`[data-shown="false"]`, css.Decls("display: var(--menu-gone, grid); grid-template-rows: 0fr; visibility: hidden")),
			css.AttrSel(`[data-first="true"]`, css.Decls("background: var(--fw-subtle-hover)")),
			css.Media("(prefers-reduced-motion: no-preference)", css.Transition("grid-template-rows var(--menu-time, var(--fw-duration-fast)) var(--fw-ease), visibility var(--menu-time, var(--fw-duration-fast))")))
	}}
	// Its room folds around it: the entry itself would keep its padding.
	menuFoldStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; display: grid; min-width: 0; min-height: 0; overflow: clip"), css.RawDecl("overflow-clip-margin", "var(--fw-space-2xs)"))
	}}
	menuEntryStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("box-sizing: border-box; display: flex; flex-direction: var(--entry-way, row); align-items: center; justify-content: var(--menu-place, flex-start); gap: var(--entry-gap, var(--fw-space-sm)); width: 100%; min-width: 0; min-block-size: var(--menu-tall); padding: var(--menu-entry); border-inline-start: var(--entry-bar, var(--fw-border-width-accent)) solid transparent; border-radius: var(--entry-round, 0); font-size: var(--entry-text, var(--fw-text-base)); text-decoration: none; color: var(--menu-ink, var(--fw-fg-soft)); box-shadow: var(--entry-edge, none)"),
			css.Media("(hover: hover)", css.Hover(css.Decls("background: var(--fw-subtle-hover); color: var(--fw-fg)"))),
			css.AttrSel(`[data-here="true"]`, css.Decls("color: var(--fw-fg); font-weight: var(--fw-weight-semibold); border-inline-start-color: var(--fw-bar-accent); background: var(--fw-surface)")),
			ds.FocusRing, ds.Touch())
	}}
	menuSignStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: inline-flex; flex: none; align-items: center; opacity: var(--menu-faint, 1)"))
	}}
	menuNameStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("flex: var(--entry-grow, 1); min-width: 0; max-inline-size: 100%; text-align: var(--entry-align, start); overflow-wrap: break-word"))
	}}
	// The commands of a line lie over its end, so that nothing moves when they come.
	menuHeadRowStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; display: grid; --dots-end: calc(var(--menu-sign) + var(--fw-space-xs))"))
	}}
	menuDotsStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block-start: 0; inset-inline-end: var(--dots-end, 0px); display: flex; align-items: center; min-block-size: var(--menu-tall); background: var(--fw-bg)"),
			css.Media("(hover: none)", css.Decls("display: none")))
	}}
	menuFootStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: var(--menu-top, static); inset-block-end: calc(-1 * var(--fw-border-width)); z-index: 1; display: flex; flex-direction: var(--menu-way, row); align-items: center; justify-content: space-between; gap: var(--fw-space-2xs); margin-block-start: auto; margin-inline: calc(-1 * var(--menu-side)); padding: var(--fw-space-xs) var(--menu-side); background: var(--menu-ground, transparent); border-block-start: var(--menu-edge, none); box-shadow: 0 var(--menu-spill, 0px) 0 var(--menu-ground, transparent)"))
	}}
	menuNoneStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; padding-inline: var(--fw-space-xs); font-size: var(--fw-text-sm); color: var(--fw-muted); overflow-wrap: anywhere"))
	}}
)
