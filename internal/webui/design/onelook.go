// SPDX-License-Identifier: MIT

package design

import (
	"github.com/monstercameron/GoWebFrameWerks/css"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// foldSign is the one sign for something that opens: an angle that points right while it is closed and
// down once it is open. It stands before the words, as large as IconChevron beside a heading of 1rem.
const foldSign = `content: ""; flex: none; box-sizing: border-box; inline-size: 0.5rem; block-size: 0.5rem; margin-inline: var(--fw-space-2xs); border: solid var(--fw-muted); border-width: 0 calc(1.5 * var(--fw-border-width)) calc(1.5 * var(--fw-border-width)) 0; transform: rotate(-45deg)`

// oneLook gives the parts of Widgets that do the same thing the same look on every page.
func oneLook() []css.GlobalRule {
	const (
		strip  = `[role="group"][data-orientation="horizontal"]`
		legend = `button[id*="-legend-"]`
		panel  = `button[aria-expanded] > [data-up]`
	)
	down := css.Decls("transform: rotate(45deg)")
	turns := css.Media("(prefers-reduced-motion: no-preference)", css.Transition("transform var(--fw-duration-fast) var(--fw-ease)"))
	return append(append(within(), layout()...), []css.GlobalRule{
		// One of a few: buttons joined in one frame. With little room they go on in the next line and
		// fill it. The widget either lets them scroll out of sight or takes them apart
		// (monstercameron/GoWebFrameWidgets#282). The frame is an outline: a border would make it higher than
		// the fields and buttons beside it.
		css.Global(css.LayerWhen, strip, css.Decls("min-block-size: var(--c-icon); inline-size: fit-content; max-inline-size: 100%; flex-wrap: wrap; gap: var(--fw-border-width); overflow: clip; border: 0; outline: var(--fw-line-default); outline-offset: calc(-1 * var(--fw-border-width)); border-radius: var(--fw-radius-sm); background: var(--fw-border)")),
		css.Global(css.LayerWhen, strip+" > button", css.Decls("flex: 1 1 auto; padding-block: var(--fw-space-2xs); max-inline-size: 100%; border: 0; border-radius: 0; white-space: normal; overflow-wrap: anywhere; outline-offset: calc(-1 * var(--fw-focus-width))")),

		// What says that there is nothing starts where everything else on the page starts. The widget
		// centres it unless each place asks for something else.
		css.Global(css.LayerWhen, `[data-align=""][data-layout]`, css.Decls("align-items: flex-start; text-align: start; padding-inline: 0")),
		// Right below the head of a page it begins as high as the answer of every other page.
		css.Global(css.LayerWhen, `[data-page] > [data-align=""][data-layout]`, css.Decls("justify-content: flex-start; min-height: 0; padding-block: 0")),
		// A question box before the first message keeps no room for messages.
		css.Global(css.LayerWhen, `[role="log"]:empty`, css.Decls("display: none")),

		// The quiet button at the end of a panel's title ends where the panel ends: the room around its
		// words hangs out.
		css.Global(css.LayerWhen, `[data-open] > :is(h2, h3, h4, h5, h6) + div`, css.Decls("margin-inline-end: calc(-1 * var(--fw-space-2xs))")),

		// With large letters the words of a notice go below its sign and use the edges, so that no amount
		// is divided.
		css.Global(css.LayerWhen, "[data-notice]", css.Container(slimList, css.Decls("flex-wrap: wrap; gap: var(--fw-space-2xs); padding-inline: var(--fw-space-sm)"))),
		css.Global(css.LayerWhen, "[data-notice] > div", css.Container(slimList, css.Decls("flex: 1 1 100%"))),

		// Something that opens. The browser draws a triangle for one widget, and another one has a
		// triangle that points down while it is closed (monstercameron/GoWebFrameWidgets#281).
		css.Global(css.LayerWhen, "details > summary", css.Decls("display: flex; align-items: center; gap: var(--fw-space-2xs)")),
		css.Global(css.LayerWhen, "details > summary::before", css.Decls(foldSign), turns),
		css.Global(css.LayerWhen, "details[open] > summary::before", down),
		css.Global(css.LayerWhen, panel, css.Decls("display: grid; order: -1; place-items: center; font-size: 0; transform: none")),
		css.Global(css.LayerWhen, panel+"::before", css.Decls(foldSign), turns),
		css.Global(css.LayerWhen, `button[aria-expanded="true"] > [data-up]::before`, down),

		// The legend of a chart is a quiet dot with a word. It still hides a series when it is pressed.
		// The widget draws a pressed button for each one that is shown (monstercameron/GoWebFrameWidgets#280).
		css.Global(css.LayerWhen, legend, css.Decls("padding-inline: var(--fw-space-xs); border-color: transparent; background: none; box-shadow: none; font-weight: var(--fw-weight-regular); color: var(--fw-fg-soft)")),
		css.GlobalMedia(css.LayerWhen, "(hover: hover)", legend+":hover", css.Decls("background: var(--fw-subtle-hover)")),
		css.Global(css.LayerWhen, legend+`[aria-pressed="false"]`, css.Decls("text-decoration: line-through; color: var(--fw-muted)")),
		css.Global(css.LayerWhen, legend+" > svg:has(rect)", css.Decls("clip-path: circle(32%)")),

		// Beside large text two words at the stops of a slider do not fit on one line of a phone.
		css.Global(css.LayerWhen, `span[style*="--c-mark:"] ~ span[style*="--c-mark:"]`, css.Container("(max-width: 15rem)", css.Decls("grid-row: 2"))),
	}...)
}

// layout keeps the menu in sight and the controls of a page head at one height.
func layout() []css.GlobalRule {
	const (
		rail  = "[data-rail]"
		scope = "[data-scope]"
	)
	return []css.GlobalRule{
		// The menu stays in place while the page scrolls. It is sticky, but the widget makes the column
		// around it no longer than the menu itself, so there is nothing to stick in
		// (monstercameron/GoWebFrameWidgets#302).
		css.Global(css.LayerWhen, "div:has(> "+rail+"):has(+ main)", css.Decls("align-self: stretch")),
		// At the end of the menu the page behind it does not start to scroll.
		css.Global(css.LayerWhen, rail, css.Decls("overscroll-behavior: contain; scrollbar-width: thin; scrollbar-color: var(--fw-border) transparent")),
		// It opens with the current page in sight, and at its top when the page is there anyway.
		css.Global(css.LayerWhen, rail+` [aria-current="page"]`, css.RawDecl("scroll-margin-block-start", "40vh"), css.RawDecl("scroll-initial-target", "nearest")),
		// With a mouse the entries stand closer, so that more of them are in sight.
		css.GlobalMedia(css.LayerWhen, "(pointer: fine)", rail+" ul", css.Decls("gap: 0")),
		css.GlobalMedia(css.LayerWhen, "(pointer: fine)", rail+" [data-nav-item]", css.Decls("padding-block: var(--fw-space-2xs)")),

		// A field without a visible name keeps no room for one, so that it lines up with the buttons
		// beside it (monstercameron/GoWebFrameWidgets#289).
		css.Global(css.LayerWhen, "label:empty", css.Decls("display: none")),
		css.Global(css.LayerWhen, scope+` [role="group"][data-orientation="horizontal"]`, css.Decls("min-block-size: var(--fw-control-icon)")),
		css.Global(css.LayerWhen, `:is([data-scope], [data-actions]):empty`, css.Decls("display: none")),
		// On a phone the choices fill their lines, so that both edges of the page stay straight.
		css.GlobalMedia(css.LayerWhen, ds.BelowMD, scope+" > *, "+scope+` > [data-row="true"] > *`, css.Decls("flex: 1 1 auto")),
		css.GlobalMedia(css.LayerWhen, ds.BelowMD, scope+" > div > button:only-of-type, "+scope+" > div > div > button:only-of-type", css.Decls("inline-size: 100%")),
		css.GlobalMedia(css.LayerWhen, ds.BelowMD, scope+" select", css.Decls("inline-size: 100%")),
	}
}

// MenuParents are the entries of the menu that other pages belong to.
var MenuParents = []string{"transactions", "settings"}

// within marks an entry of the menu while one of the pages without an entry is shown that belong to it. The
// menu says which in data-within: Widgets marks an entry only at its own address
// (monstercameron/GoWebFrameWidgets#291). The page of notifications belongs to the bell.
func within() []css.GlobalRule {
	here := css.Decls("color: var(--fw-fg); font-weight: var(--fw-weight-semibold); border-inline-start-color: var(--fw-bar-accent); background: var(--fw-surface)")
	out := []css.GlobalRule{css.Global(css.LayerWhen, `#notifications[aria-current="page"]`, css.Decls("background: var(--fw-surface); box-shadow: inset 0 calc(-1 * var(--fw-border-width-accent)) 0 var(--fw-bar-accent)"))}
	for _, id := range MenuParents {
		out = append(out, css.Global(css.LayerWhen, `[data-within="`+id+`"] [data-nav-item="`+id+`"]`, here))
	}
	return out
}
