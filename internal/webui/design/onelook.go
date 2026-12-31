// SPDX-License-Identifier: MIT

package design

import (
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/css"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// foldSign is the one sign for something that opens: an angle that points right while it is closed and
// down once it is open. It stands before the words, as large as IconChevron beside a heading of 1rem.
const foldSign = `content: ""; flex: none; box-sizing: border-box; inline-size: 0.5rem; block-size: 0.5rem; margin-inline: var(--fw-space-2xs); border: solid var(--fw-muted); border-width: 0 calc(1.5 * var(--fw-border-width)) calc(1.5 * var(--fw-border-width)) 0; transform: rotate(-45deg)`

// oneLook gives the parts of Widgets that do the same thing the same look on every page.
func oneLook() []css.GlobalRule {
	const (
		strip  = `[role="group"][data-orientation="horizontal"]:not([data-gallery])`
		legend = `button[id*="-legend-"]`
		panel  = `button[aria-expanded] > [data-up]`

		emptyFiles = `div:has(> input[type="file"]) + button`
	)
	down := css.Decls("transform: rotate(45deg)")
	turns := css.Media("(prefers-reduced-motion: no-preference)", css.Transition("transform var(--fw-duration-fast) var(--fw-ease)"))
	return append(slices.Concat(within(), layout(), titleInBar(), LargeTextRules(100)), []css.GlobalRule{
		// One of a few: buttons joined in one frame. With little room they go on in the next line and
		// fill it. The widget either lets them scroll out of sight or takes them apart
		// (monstercameron/GoWebFrameWidgets#282). The frame is an outline: a border would make it higher than
		// the fields and buttons beside it.
		css.Global(css.LayerWhen, strip, css.Decls("min-block-size: var(--c-icon); inline-size: fit-content; max-inline-size: 100%; flex-wrap: wrap; gap: var(--fw-border-width); overflow: clip; border: 0; outline: var(--fw-line-default); outline-offset: calc(-1 * var(--fw-border-width)); border-radius: var(--fw-radius-sm); background: var(--fw-border)")),
		css.Global(css.LayerWhen, strip+" > button", css.Decls("flex: 1 1 auto; padding-block: var(--fw-space-2xs); max-inline-size: 100%; border: 0; border-radius: 0; white-space: normal; overflow-wrap: anywhere; outline-offset: calc(-1 * var(--fw-focus-width))")),

		// What says that there is nothing starts where everything else on the page starts. The widget
		// centres it unless each place asks for something else.
		css.Global(css.LayerWhen, `[data-align=""][data-layout]`, css.Decls("--w-empty-justify: flex-start; align-items: flex-start; text-align: start; padding-inline: 0")),
		// Right below the head of a page it begins as high as the answer of every other page,
		// even when the page wraps it in a stack.
		css.Global(css.LayerWhen, `[data-page] > [data-align=""][data-layout], [data-page] > div:not(:has([role="tablist"], section, article)) [data-align=""][data-layout]:not([data-compact="true"])`, css.Decls("justify-content: flex-start; min-height: 0; padding-block: 0")),
		// Under tabs it begins as high as an answer does.
		css.Global(css.LayerWhen, `[role="tabpanel"]:not(:has([data-answer], section, article)) [data-align=""][data-layout]:not([data-compact="true"])`, css.Decls("justify-content: flex-start; min-height: 0; padding-block: 0")),
		// A question box before the first message keeps no room for messages.
		css.Global(css.LayerWhen, `[role="log"]:empty`, css.Decls("display: none")),

		// The quiet button at the end of a panel's title ends where the panel ends: the room around its
		// words hangs out.
		css.Global(css.LayerWhen, `[data-open] > :is(h2, h3, h4, h5, h6) + div`, css.Decls("margin-inline-end: calc(-1 * var(--fw-space-2xs))")),

		// With large letters the words of a notice go below its sign and use the edges, so that no amount
		// is divided.
		css.Global(css.LayerWhen, "[data-notice]", css.Container(slimList, css.Decls("flex-wrap: wrap; gap: var(--fw-space-2xs); padding-inline: var(--fw-space-sm)"))),
		css.Global(css.LayerWhen, "[data-notice] > div", css.Container(slimList, css.Decls("flex: 1 1 100%"))),

		// An amount whose account nobody has chosen yet has no sign before it, and no room for one: its
		// field begins where the others do.
		css.Global(css.LayerWhen, "span:empty:has(+ input)", css.Decls("display: none")),

		// The button that empties a field for files is a quiet one. The widget draws it as the main button,
		// beside that of the form, and has no option for it.
		css.Global(css.LayerWhen, emptyFiles, css.Decls("align-self: flex-start; border-color: transparent; background: none; box-shadow: none; color: var(--fw-fg)")),
		css.GlobalMedia(css.LayerWhen, "(hover: hover)", emptyFiles+":hover", css.Decls("background: var(--fw-subtle-hover)")),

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

		// Slider, meter and progress readouts in Widgets use ds.TNum, which forces the display typeface
		// with no option to choose the body font (monstercameron/GoWebFrameWidgets#358).
		css.Global(css.LayerWhen, `div:has(> :is(meter, progress), > div > :is(input[type="range"], meter, progress)) > div > label + span, div:has(> :is(meter, progress), > div > :is(input[type="range"], meter, progress)) > :is(div, progress) + span`, css.Decls("font-family: var(--fw-font-body); font-variant-numeric: tabular-nums lining-nums; letter-spacing: normal")),
	}...)
}

// layout keeps the menu in sight and the controls of a page head at one height.
// The buttons of a page on a narrow phone, without those that look like words and have no room around them: the
// heading of a group and a link.
const (
	narrowButtons    = `[data-page] :is(button, [data-actions] a, [data-align=""][data-layout] a, [data-row="true"] a):not([data-icon="true"]):not([role="tab"]):not(li[data-row] > button):not([data-way] > button):not([data-bar] > button):not([data-end]):not([data-dock] *):not([data-control="heading"]):not([data-text-link])`
	narrowButtonLook = "min-inline-size: 0; max-inline-size: 100%; box-sizing: border-box; white-space: normal; overflow-wrap: break-word; word-break: normal; padding-inline: min(var(--fw-space-md), 4vw); gap: min(var(--fw-space-xs), 2vw)"
)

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
		// Every sign has one size, whoever drew it. In a narrow menu it is larger, and each entry fills the
		// column, so that all signs and the buttons above them stand on one line.
		css.Global(css.LayerWhen, rail+" :is([data-glyph], [data-menu-button] svg)", css.Decls("inline-size: var(--menu-sign); block-size: var(--menu-sign)")),
		css.Global(css.LayerWhen, rail+" [data-menu-top] input", css.Decls("padding-inline-start: calc(var(--fw-space-xs) + var(--menu-sign) + var(--fw-space-sm) + var(--fw-border-width))")),
		css.Global(css.LayerWhen, rail+" [data-menu-button]", css.Decls("inline-size: var(--menu-tall); block-size: var(--menu-tall)")),
		// The mark of the app stands on the line of the signs below it, and not where the widest page begins.
		css.Global(css.LayerWhen, `:root:has(`+rail+`[data-column="true"]) header[data-sticky="true"] > div`, css.Decls("max-width: none; padding-inline-start: calc(var(--fw-space-sm) + var(--fw-border-width-accent) + var(--fw-space-xs) + ("+menuSign+" - var(--fw-size-bar-mark)) / 2)")),
		// The number on a button lets a press through to it (monstercameron/GoWebFrameWidgets#309).
		css.Global(css.LayerWhen, "[data-badge-placement]:not(:has(button))", css.Decls("pointer-events: none; translate: 20% -10%")),
		// Below a slim picture the numbers stand on a line with the hint, without a rule above them, and take
		// the whole width while they are open.
		css.Global(css.LayerWhen, `[data-piece-foot] :is(details, details > summary)`, css.Decls("border: 0")),
		css.Global(css.LayerWhen, `[data-piece-foot] > :is(details[open], :has([aria-expanded="true"], details[open]))`, css.Decls("flex: 1 0 100%")),
		// A sign alone in its button stands in the middle of it, not on the line of words that are not there.
		css.Global(css.LayerWhen, `:is(a, button)[data-icon="true"] svg`, css.Decls("display: block")),
		css.Global(css.LayerWhen, rail+" button [data-area]", css.Decls("color: "+areaInk)),
		css.Global(css.LayerWhen, rail+" li > div > span", css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); inline-size: 100%")),

		// Keep placeholder text at WCAG AA contrast (var(--fw-muted) is >= 5.3:1 on all CashFlux surfaces)
		// and disable Firefox's translucent placeholder opacity.
		css.Global(css.LayerWhen, ":is(input, textarea)::placeholder", css.Decls("color: var(--fw-muted); opacity: 1")),
		// Keep sticky chrome anchored while a11y scroll-lock sets overflow: hidden on both html and body.
		// With html locked, overflow: hidden on body makes body a separate scroll container at scrollTop 0,
		// shifting position: sticky chrome to -scrollY (upstream GoWebFrameWerks a11y_wasm.go).
		css.Global(css.LayerWhen, `body[style*="overflow: hidden"]`, css.Decls("overflow: clip !important")),
		// What scrolls in a drawer cuts off the ring around a button at its edge
		// until Widgets v0.21 (monstercameron/GoWebFrameWidgets#272). It gets room for it, and what is in it stays where it is.
		css.Global(css.LayerWhen, `[role="dialog"] > div:last-child`, css.Decls("margin-inline: calc(-1 * var(--fw-space-xs)); padding-inline: var(--fw-space-xs); padding-block-end: var(--fw-space-xs)")),
		// A field without a visible name keeps no room for one, so that it lines up with the buttons
		// beside it (monstercameron/GoWebFrameWidgets#289).
		css.Global(css.LayerWhen, "label:empty", css.Decls("display: none")),
		css.Global(css.LayerWhen, scope+` [role="group"][data-orientation="horizontal"]`, css.Decls("min-block-size: var(--fw-control-icon)")),
		css.Global(css.LayerWhen, `:is([data-scope], [data-actions]):empty`, css.Decls("display: none")),
		css.Global(css.LayerWhen, `[data-subrow]:not(:has([data-scope]:not(:empty), [data-links]))`, css.Decls("display: none")),
		// Keep scope selects compact in the desktop sub-row instead of stretching to 100% or hidden option widths.
		css.Global(css.LayerWhen, `[data-opening-head="true"] [data-scope] select`, css.Decls("inline-size: auto; max-inline-size: 100%; field-sizing: content; padding-inline: var(--fw-space-sm)")),
		// Bound combobox popups inside forms so they do not cover sticky Save actions.
		css.Global(css.LayerWhen, `[data-form-room] [role="listbox"]`, css.Decls("max-block-size: min(var(--fw-size-popup), 35dvh)")),
		// On the narrowest phones the main action is words alone, so that it stays beside the title.
		css.GlobalMedia(css.LayerWhen, "(max-width: 22.75rem)", `[data-actions] > :is(a, button) > span[aria-hidden="true"]`, css.Decls("display: none")),
		// At 320 px (and with large text) page buttons use the dock's tighter side padding so words do not
		// break in the middle (R7-specialist-6-5). Dock buttons keep their own overflow-wrap: normal rule.
		css.GlobalMedia(css.LayerWhen, "(max-width: 20rem)", narrowButtons, css.Decls(narrowButtonLook)),
		// On a phone the choices fill their lines, so that both edges of the page stay straight.
		css.GlobalMedia(css.LayerWhen, ds.BelowMD, scope+" > *, "+scope+` > [data-row="true"] > *`, css.Decls("flex: 1 1 auto")),
		// Keep removable chips compact pills on phones instead of stretching across the row.
		css.GlobalMedia(css.LayerWhen, ds.BelowMD, scope+` > [data-row="true"] > :has(> button[id$="-remove"])`, css.Decls("flex: 0 1 auto; inline-size: fit-content; max-inline-size: 100%")),
		css.GlobalMedia(css.LayerWhen, ds.BelowMD, scope+` :has(> button[id$="-remove"]) > button[id$="-remove"]`, css.Decls("flex: 0 0 auto")),
		css.GlobalMedia(css.LayerWhen, ds.BelowMD, scope+" > div > button:only-of-type, "+scope+" > div > div > button:only-of-type", css.Decls("inline-size: 100%")),
		css.GlobalMedia(css.LayerWhen, ds.BelowMD, scope+" select", css.Decls("inline-size: 100%")),
	}
}

// titleInBar puts the title of a page into the bar of the app, right of its mark and in line with the page
// below, while the menu stands beside the page. There it stays in sight, with the two lines of its area on the
// line of the bar. The page then begins with what it is looking at and what can be done, or with its answer.
// The title stays the first thing of the page for a screen reader.
func titleInBar() []css.GlobalRule {
	const (
		column = `:root:has([data-rail][data-column="true"]):not(:has([data-large-text="true"]))`
		head   = column + ` [data-page] > header`
		title  = head + ` > h1`
		// A page that begins with its tabs has them right below its head, unless the head holds its opening.
		tabbed = head + `:not([data-opening-head="true"]):has(+ div > [role="tablist"]):has([data-scope], [data-actions] > *)`
	)
	wide := func(sel string, decls ...css.Rule) css.GlobalRule {
		return css.GlobalMedia(css.LayerWhen, "(min-width: 56.25rem)", sel, decls...)
	}
	return []css.GlobalRule{
		// When large text keeps the title in the page, give it a full line above the answer and actions on wide screens.
		wide(`:root:has([data-large-text="true"]) [data-page] > header > h1`, css.Decls("flex-basis: 100%")),
		wide(head, css.Decls("align-items: flex-start; border-block-end: none; padding-block-end: 0")),
		// Align the actions with the first line of the opening answer and wrap before overflowing.
		wide(head+`[data-opening-head="true"] > [data-actions]`, css.Decls("flex-wrap: wrap; justify-content: flex-end; min-width: 0")),
		// Without an answer, links, filters or buttons nothing is left of the head.
		wide(head+`:not(:has([data-lead], [data-links], [data-scope], [data-actions] > *))`, css.Decls("min-block-size: 0; margin-block-end: calc(-1 * var(--fw-space-lg))")),
		// An opening keeps the place of its filter while that has nothing to choose from.
		wide(head+`[data-opening-head="true"]:not(:has([data-lead], [data-links], [data-scope]:not(:empty), [data-actions] > *))`, css.Decls("min-block-size: 0; margin-block-end: calc(-1 * var(--fw-space-lg))")),
		// Tabs share their line with the filters and buttons, which stand at its end. So the tabs stay where they
		// are when one of them has a button that another has not.
		// The head keeps its place, because the title takes its own from it, and lets a press through to the tabs.
		wide(tabbed, css.Decls("pointer-events: none; margin-block-end: calc(-1 * (var(--fw-control-icon) + var(--fw-space-lg)))")),
		wide(tabbed+` > :is([data-scope], [data-actions])`, css.Decls("pointer-events: auto; position: relative; z-index: 1; inset-block-start: calc(-1 * var(--fw-space-xs))")),
		wide(tabbed+` > [data-scope]`, css.Decls("flex: none; margin-inline-start: auto")),
		wide(tabbed+` > [data-scope]:not(:empty) ~ [data-actions]`, css.Decls("margin-inline-start: 0")),
		// It has no place of its own from the side, so it begins where the page does.
		wide(title, css.Decls("position: fixed; inset-block-start: 0; z-index: var(--fw-z-sticky); box-sizing: border-box; align-items: center; block-size: "+barHeight+"; max-inline-size: max(0px, calc(100vw - var(--fw-size-nav-rail) - var(--bar-end, var(--fw-size-table)) - var(--fw-space-lg) - var(--fw-gutter-site) - var(--fw-space-md) - var(--fw-space-sm))); min-inline-size: 0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; padding-block: var(--fw-size-bar-thin) 0; padding-inline-end: 0.2em; border-block-end: "+titleLine)),
		wide(`:root:has([data-rail][data-slim="true"]):not(:has([data-large-text="true"])) [data-page] > header > h1`, css.Decls("max-inline-size: max(0px, calc(100vw - var(--fw-size-nav-rail-slim) - var(--bar-end, var(--fw-size-table)) - var(--fw-space-lg) - var(--fw-gutter-site) - var(--fw-space-md) - var(--fw-space-sm)))")),
		// Besley letters overhang their advance width and tight 24px line box; padding with matching negative
		// margins keeps glyphs such as "g" in "Bills & recurring" unclipped while preserving ellipsis overflow.
		wide(title+` > [data-title-text]`, css.Decls("min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; padding-inline-end: 0.2em; margin-inline-end: -0.2em; padding-block: 0.35em; margin-block: -0.35em")),
		// The ring of the focus stays in sight below the edge of the window.
		wide(title+":focus-visible", css.Decls("outline-offset: calc(-1 * var(--fw-border-width-accent))")),
		wide(title+` > span:not([data-title-text])`, css.Decls("margin-block: 0; translate: none")),
		// Above a narrow menu the mark stands alone, and the title takes the place of the name.
		wide(`:root:has([data-rail][data-slim="true"]) header[data-sticky="true"] a:first-child`, css.Decls("font-size: 0")),
	}
}

// within marks the bell while the page of notifications is shown, which has no entry in the menu.
func within() []css.GlobalRule {
	return []css.GlobalRule{css.Global(css.LayerWhen, `#notifications[data-here="true"]`, css.Decls("background: var(--fw-surface); box-shadow: inset 0 calc(-1 * var(--fw-border-width-accent)) 0 var(--fw-bar-accent)"))}
}
