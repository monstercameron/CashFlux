// SPDX-License-Identifier: MIT

package design

import "github.com/monstercameron/GoWebFrameWerks/css"

// forced is a system that chooses the colours, as Windows does with a contrast theme. The browser then
// takes the backgrounds away and draws every line in the colour of the text, hidden lines as well.
const forced = "(forced-colors: active)"

// ownInk keeps an element in the colour it is drawn in, whoever chooses the colours.
var ownInk = css.RawDecl("forced-color-adjust", "none")

// contrast keeps the pictures and what is chosen in sight where the system chooses the colours.
func contrast() []css.GlobalRule {
	const chosen = `[role="group"][data-orientation="horizontal"] > button[aria-pressed="true"]`
	return []css.GlobalRule{
		// In High Contrast, drawer meters sit outside [data-area] so areaInk would fall back to white --fw-border-strong.
		css.Global(css.LayerWhen, `[data-theme="contrast"] #modal-root [role="meter"]`, css.Decls("--c-area: var(--fw-blue)")),
		// In High Contrast, every ghost button keeps a visible edge without reaching outside its drawer.
		css.Global(css.LayerWhen, `[data-theme="contrast"] [data-ghost]`, css.Decls("border-color: var(--fw-border-strong)")),
		css.Global(css.LayerWhen, `[data-theme="contrast"] [data-bare="true"]`, css.Decls("margin-inline-end: 0")),
		// A bar, a mark and a point are elements without words.
		css.GlobalMedia(css.LayerWhen, forced, `:is(main, [role="dialog"]) :is(span, div):is(:empty, [role="meter"])`, ownInk),
		// One of a few is in the colour that the system has for what is chosen.
		css.GlobalMedia(css.LayerWhen, forced, chosen, ownInk, css.Decls("background: Highlight; color: HighlightText")),
		// Every entry of the menu, of the bar of a phone and every tab has a line. Only that of the open one is to be seen.
		css.GlobalMedia(css.LayerWhen, forced, `[data-rail] :is([data-nav-item]:not([data-here="true"]), button[aria-controls])`, css.Decls("border-inline-start-color: Canvas")),
		css.GlobalMedia(css.LayerWhen, forced, `[data-has-bottom-bar="true"] > nav :is(a, button):not([aria-current="page"])`, css.Decls("border-block-start-color: Canvas")),
		// The arrow that opens a row stands close to its name, as that of a group does, and has no frame either.
		css.GlobalMedia(css.LayerWhen, forced, `button[data-control="fold"]`, css.Decls("border-color: Canvas")),
		css.GlobalMedia(css.LayerWhen, forced, `[role="tab"]:not([aria-selected="true"])`, css.Decls("border-color: Canvas")),
		// Focused selects and form inputs keep a visible forced-colors outline.
		css.GlobalMedia(css.LayerWhen, forced, `:is(select, input, textarea):focus-visible`, css.Decls("outline: 2px solid Highlight; outline-offset: 2px")),
		css.GlobalMedia(css.LayerWhen, forced, `select:focus`, css.Decls("outline: 2px solid Highlight; outline-offset: 2px")),
	}
}
