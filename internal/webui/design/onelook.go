// SPDX-License-Identifier: MIT

package design

import "github.com/monstercameron/GoWebFrameWerks/css"

// foldSign is the one sign for something that opens: an angle that points right while it is closed and
// down once it is open. closed is where it points from the start.
const foldSign = `content: ""; flex: none; box-sizing: border-box; inline-size: 0.4375rem; block-size: 0.4375rem; margin-inline: var(--fw-space-2xs); border: solid var(--fw-muted); border-width: 0 var(--fw-border-width-strong) var(--fw-border-width-strong) 0; transform: rotate(-45deg)`

// oneLook gives the parts of Widgets that do the same thing the same look on every page.
func oneLook() []css.GlobalRule {
	const (
		strip  = `[role="group"][data-orientation="horizontal"]`
		legend = `button[id*="-legend-"]`
		panel  = `button[aria-expanded] > [data-up]`
	)
	down := css.Decls("transform: rotate(45deg)")
	turns := css.Media("(prefers-reduced-motion: no-preference)", css.Transition("transform var(--fw-duration-fast) var(--fw-ease)"))
	return []css.GlobalRule{
		// One of a few: buttons joined in one frame. With little room they go on in the next line and
		// fill it. The widget either lets them scroll out of sight or takes them apart
		// (monstercameron/GoWebFrameWidgets#282).
		css.Global(css.LayerWhen, strip, css.Decls("inline-size: fit-content; max-inline-size: 100%; flex-wrap: wrap; gap: var(--fw-border-width); overflow: clip; border: var(--fw-line-default); border-radius: var(--fw-radius-sm); background: var(--fw-border)")),
		css.Global(css.LayerWhen, strip+" > button", css.Decls("flex: 1 1 auto; max-inline-size: 100%; border: 0; border-radius: 0; white-space: normal; overflow-wrap: anywhere; outline-offset: calc(-1 * var(--fw-focus-width))")),

		// Something that opens. The browser draws a triangle for one widget, and another one has a
		// triangle that points down while it is closed (monstercameron/GoWebFrameWidgets#281).
		css.Global(css.LayerWhen, "details > summary", css.Decls("display: flex; align-items: center; gap: var(--fw-space-2xs)")),
		css.Global(css.LayerWhen, "details > summary::before", css.Decls(foldSign), turns),
		css.Global(css.LayerWhen, "details[open] > summary::before", down),
		css.Global(css.LayerWhen, panel, css.Decls("display: grid; place-items: center; font-size: 0; transform: none")),
		css.Global(css.LayerWhen, panel+"::before", css.Decls(foldSign), turns),
		css.Global(css.LayerWhen, `button[aria-expanded="true"] > [data-up]::before`, down),

		// The legend of a chart is a quiet dot with a word. It still hides a series when it is pressed.
		// The widget draws a pressed button for each one that is shown (monstercameron/GoWebFrameWidgets#280).
		css.Global(css.LayerWhen, legend, css.Decls("padding-inline: var(--fw-space-xs); border-color: transparent; background: none; box-shadow: none; font-weight: var(--fw-weight-regular); color: var(--fw-fg-soft)")),
		css.GlobalMedia(css.LayerWhen, "(hover: hover)", legend+":hover", css.Decls("background: var(--fw-subtle-hover)")),
		css.Global(css.LayerWhen, legend+`[aria-pressed="false"]`, css.Decls("text-decoration: line-through; color: var(--fw-muted)")),
		css.Global(css.LayerWhen, legend+" > svg:has(rect)", css.Decls("inline-size: 0.75rem; block-size: 0.75rem; clip-path: circle(43%)")),

		// The word at a stop of a slider stays between its two ends: at the end it stands before the stop,
		// at the start behind it. The widget centres it and lets it leave the card
		// (monstercameron/GoWebFrameWidgets#279).
		css.Global(css.LayerWhen, `span[style*="--c-mark:"]`, css.Decls("transform: translateX(calc(-1 * var(--c-mark)))")),
	}
}
