// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// slimRow is where the buttons of a drawer do not fit beside each other any more.
const slimRow = "(max-width: 24rem)"

// buttonRoomStyle is around a row of buttons, which looks at the room it has and not at the window.
var buttonRoomStyle = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("container-type: inline-size; min-width: 0")) }}

// flushStartStyle pulls a small ghost button's padding out so its label starts on the left edge.
var flushStartStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("margin-inline-start: calc(-1 * var(--fw-space-sm))"))
}}

// stickyBarStyle pins a panel's footer action row flush to the lower edge of the scrolling drawer.
// It extends past the drawer body's bottom focus-ring padding so scrolling content never peeks below it.
var stickyBarStyle = ds.Lazy{Build: func() css.Sheet {
	const ringPad = "max(var(--fw-space-xs), var(--w-ring, var(--fw-space-2xs)))"
	return css.Style(css.Decls("position: sticky; inset-block-end: calc(-1 * "+ringPad+"); z-index: var(--fw-z-sticky); display: grid; gap: var(--fw-space-xs); background: var(--fw-bg); border-block-start: var(--fw-line-subtle); padding: var(--fw-space-sm) var(--fw-space-xs) calc(var(--fw-space-sm) + "+ringPad+"); margin: var(--fw-space-sm) calc(-1 * var(--fw-space-xs)) calc(-1 * "+ringPad+")"),
		css.Media(ds.Short, css.Decls("position: static; border-block-start: none; padding: 0; margin: var(--fw-space-sm) 0 0")))
}}

// stickyActionsRowStyle keeps Save and Cancel right-aligned at the end of a drawer.
var stickyActionsRowStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("display: flex; flex-wrap: wrap; align-items: center; justify-content: flex-end; gap: var(--fw-space-xs) var(--fw-space-sm)"))
}}

// FlushStart aligns a small ghost button's text with the surrounding left edge.
func FlushStart() h.Item { return flushStartStyle.Sheet() }

// StickyFooter keeps a panel's closing note and action buttons pinned to the bottom of a drawer.
// Inside a Workbench panel, buttonRowRules switches it to static inline flow so it never floats over fields.
func StickyFooter(_ context.Context, note h.Node, buttons ...h.Item) h.Node {
	parts := []h.Item{stickyBarStyle.Sheet(), h.Data("sticky-footer", "")}
	if note != nil {
		parts = append(parts, note)
	}
	parts = append(parts, h.Div(append([]h.Item{stickyActionsRowStyle.Sheet()}, buttons...)...))
	return h.Div(parts...)
}

// buttonRow holds the buttons for one record. Where they need more than one line each line is filled, so that
// the buttons end where everything else does.
func buttonRow(buttons ...h.Item) h.Node {
	return h.Div(buttonRoomStyle.Sheet(), h.Div(append([]h.Item{filterRowStyle.Sheet(), h.Data("button-row", "")}, buttons...)...))
}

// withMoreStyle holds two buttons as they stand in the row.
var withMoreStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("display: flex; flex-wrap: nowrap; align-items: center; gap: var(--fw-space-xs) var(--fw-space-sm); min-width: 0"))
}}

// withMore keeps More on the line of the last action, so that it never has a line for itself.
func withMore(last h.Item, more h.Node) h.Node {
	return h.Span(withMoreStyle.Sheet(), h.Data("with-more", ""), last, more)
}

// buttonRowRules are for the rows that a widget draws: the buttons of a form and of a notice.
func buttonRowRules() []css.GlobalRule {
	const (
		formRow           = "[data-form-room] form > div:has(> button[type=\"submit\"])"
		drawerDock        = `[role="dialog"] [data-form-room] form[data-form-sticky] > [data-form-actions="true"]`
		workbenchFooter   = `[data-workbench] [data-sticky-footer]:not([role="dialog"] *)`
		workbenchDock     = `[data-workbench] [data-form-room] form[data-form-sticky] > [data-form-actions="true"]:not([role="dialog"] *)`
		inlineFooterDecls = "position: static; inset-block-end: auto; z-index: auto; background: transparent; padding-inline: 0; padding-block-end: 0; margin-inline: 0; margin-block-end: 0"
		ringPad           = "max(var(--fw-space-xs), var(--w-ring, var(--fw-space-2xs)))"
	)
	return []css.GlobalRule{
		css.Global(css.LayerWhen, workbenchFooter, css.Decls(inlineFooterDecls)),
		css.Global(css.LayerWhen, workbenchDock, css.Decls(inlineFooterDecls)),
		css.Global(css.LayerWhen, drawerDock,
			css.Decls("inset-block-end: calc(-1 * "+ringPad+"); background: var(--fw-bg); padding-inline: var(--fw-space-xs); padding-block-end: calc(var(--fw-space-sm) + "+ringPad+"); margin-inline: calc(-1 * var(--fw-space-xs)); margin-block-end: calc(-1 * "+ringPad+")"),
			css.Media(ds.Short, css.Decls("padding-inline: 0; padding-block-end: 0; margin-inline: 0; margin-block-end: 0"))),
		css.Global(css.LayerWhen, "[data-button-row]", css.Container(slimRow, css.Decls("align-items: flex-start"))),
		css.Global(css.LayerWhen, "[data-button-row] > *", css.Container(slimRow, css.Decls("flex: 1 1 auto"))),
		css.Global(css.LayerWhen, "[data-button-row] > [data-with-more]", css.Container(slimRow, css.Decls("flex: 1 0 auto; max-inline-size: 100%"))),
		css.Global(css.LayerWhen, "[data-with-more] > *", css.Container(slimRow, css.Decls("flex: 1 1 auto"))),
		// Two more words fit on a line with less room beside them.
		css.Global(css.LayerWhen, "[data-button-row] :is(button, a)", css.Container(slimRow, css.Decls("padding-inline: var(--fw-space-xs)"))),
		css.Global(css.LayerWhen, "[data-button-row] > * > button", css.Container(slimRow, css.Decls("inline-size: 100%"))),
		// Keep the More button on one line at all widths; the sibling action wraps instead.
		css.Global(css.LayerWhen, `[data-with-more] > :not(:has([aria-haspopup="menu"]))`, css.Decls("min-width: 0")),
		css.Global(css.LayerWhen, `[data-with-more] :has(> [aria-haspopup="menu"])`, css.Decls("flex: none; min-inline-size: max-content")),
		css.Global(css.LayerWhen, `[data-with-more] [aria-haspopup="menu"]`, css.Decls("white-space: nowrap; flex: none; flex-wrap: nowrap; inline-size: max-content; min-inline-size: max-content; overflow-wrap: normal; word-break: normal")),
		css.Global(css.LayerWhen, `[data-with-more] [aria-haspopup="menu"] > *`, css.Decls("white-space: nowrap; flex: none")),
		css.Global(css.LayerWhen, `[data-actions] [aria-haspopup="menu"]`, css.Decls("white-space: nowrap; flex: none; flex-wrap: nowrap; min-inline-size: max-content; overflow-wrap: normal; word-break: normal")),
		css.Global(css.LayerWhen, `[data-actions] [aria-haspopup="menu"] > *`, css.Decls("white-space: nowrap; flex: none")),
		// Keep a More menu compact and aligned left when it wraps below the primary buttons on phones.
		css.Global(css.LayerWhen, "[data-button-row] :has(> [aria-haspopup=\"menu\"])", css.Container(slimRow, css.Decls("flex: 0 0 auto; min-inline-size: max-content; margin-inline-start: calc(-1 * var(--fw-space-sm))")), css.Media(forced, css.Decls("margin-inline-start: 0"))),
		css.Global(css.LayerWhen, "[data-button-row] :has(> [aria-haspopup=\"menu\"]) > button", css.Container(slimRow, css.Decls("inline-size: max-content; min-inline-size: max-content; white-space: nowrap; flex-wrap: nowrap"))),
		css.Global(css.LayerWhen, formRow+" > button", css.Container(slimRow, css.Decls("flex: 1 1 auto"))),
		// What is not about saving stands at the other end.
		css.Global(css.LayerWhen, formRow+" > button[data-aside]:has(+ :not([data-aside]))", css.Decls("margin-inline-end: auto")),
		// The button of a notice begins where its words do. In a slim notice the words start at the edge,
		// so the buttons align there too and keep room for long words at large text.
		css.Global(css.LayerWhen, "[data-notice] > [aria-hidden] ~ [data-placement]:not([data-placement=\"trailing\"])",
			css.Decls("box-sizing: border-box; padding-inline-start: min(calc(var(--fw-text-xl) + var(--fw-space-sm)), 10vw)"),
			css.Container(slimList, css.Decls("padding-inline-start: 0"))),
		css.Global(css.LayerWhen, "[data-notice] [data-in=\"alert\"]",
			css.Container(slimList, css.Decls("padding-inline: min(var(--c-px), 5vw)"))),
	}
}
