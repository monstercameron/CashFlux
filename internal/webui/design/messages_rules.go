// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// Messages draws the messages. The shell puts it on the page once. A message covers no button of an open
// drawer, question or dock: those keep as much room free at their lower end as the message takes, however
// large the text is.
func Messages(ctx context.Context) h.Node {
	r := Use(ctx)
	return h.Fragment(
		h.Style(h.Text(func(t *rx.Track) string {
			return pageStart(r.Toasts.pageStart.Get(t)) + chromeVars(r.Toasts.height.Get(t), r.dock.Get(t), r.bar.Get(t), r.barEnd.Get(t), r.bottom.Get(t)) +
				surfaceRoom(r.Toasts.kept.Get(t))
		})),
		r.Toasts.Node(ctx))
}

// messageRoom tells the document how high the messages, the inside of the dock and the header are. The messages lie in
// another branch of the document than what makes room for them, so only its root can hold these numbers.
func messageRoom(message, dock, bar float64) string {
	return chromeVars(message, dock, bar, 0, 0)
}

// aroundMessage is what a message leaves free below and above it.
const aroundMessage = "max(var(--fw-space-md), var(--cf-safe-bottom, env(safe-area-inset-bottom))) + var(--fw-space-sm)"

// surfaceRoom is the room for messages of an open drawer or question, which can stay when they have gone.
func surfaceRoom(kept float64) string {
	if kept <= 0 {
		return ""
	}
	px := strconv.FormatFloat(kept, 'f', 1, 64) + "px"
	return css.RenderGlobalCSS([]css.GlobalRule{
		css.Global(css.LayerBase, ":is("+openSurface+", [data-top]:has(> "+openSurface+"))", css.Decls("--message-room: calc("+px+" + "+aroundMessage+")")),
	})
}

// pageStart says how wide the list of pages beside the page is, which no strip of messages covers.
func pageStart(start float64) string {
	if start <= 0 {
		return ""
	}
	return css.RenderGlobalCSS([]css.GlobalRule{css.Global(css.LayerBase, ":root", css.Decls("--page-start: "+strconv.FormatFloat(start, 'f', 1, 64)+"px"))})
}

func chromeVars(message, dock, bar, barEnd, bottom float64) string {
	var rules []css.GlobalRule
	say := func(name string, height float64, around string) {
		if height > 0 {
			px := strconv.FormatFloat(height, 'f', 1, 64) + "px"
			rules = append(rules, css.Global(css.LayerBase, ":root", css.Decls(name+": calc("+px+" + "+around+")")))
		}
	}
	say("--message-room", message, aroundMessage)
	say("--dock-room", dock, "2 * var(--fw-space-sm) + var(--fw-space-xs)")
	say("--bar-height", bar, "var(--fw-border-width)")
	if barEnd > 0 {
		px := strconv.FormatFloat(barEnd, 'f', 1, 64) + "px"
		rules = append(rules, css.Global(css.LayerBase, ":root", css.Decls("--bar-end: "+px)))
	}
	if bottom > 0 {
		px := strconv.FormatFloat(bottom, 'f', 1, 64) + "px"
		rules = append(rules, css.Global(css.LayerBase, ":root", css.Decls("--bottom-bar-height: "+px)))
	}
	return css.RenderGlobalCSS(rules)
}

// messageRules make the room. An open drawer or question covers the bottom bar and the dock, so the
// messages go down to the edge of the window then. When messages would cover more than half the room
// between the header and the bottom edge of a page without a dock or dialog, they sit below the page.
func messageRules() []css.GlobalRule {
	const (
		drawer = openSurface + `[data-width][data-side]:not([data-side="top"])`
		viewer = openSurface + `:has(> [data-arrows])`
		middle = `[data-top]:has(> ` + openSurface + `)`
		pinned = `[data-dock][data-pinned="true"]`
		beside = `:is(a, button, input, select, textarea, summary, [tabindex]):not([data-dock] *)`
		rests  = "scroll-margin-bottom: var(--message-room, 0px)"
		modal  = drawer + `, [data-top] > ` + openSurface + `, ` + openSurface + ` > [data-arrows]`
		open   = `:root:has(` + modal + `) [data-toast-width]`
		flow   = `[data-toast-width][data-flow="true"]`
		strip  = `:root:not(:has(` + modal + `)) [data-toast-width]:not([data-flow="true"]):has([data-tone])`
		page   = `:root:not(:has(` + modal + `, ` + flow + `)) [data-page]:not(:has(` + pinned + `))`
		moving = "(prefers-reduced-motion: no-preference)"
		how    = " var(--fw-duration-moderate) var(--fw-ease-out)"
	)
	room := func(least string) css.Rule {
		return css.Decls("padding-block-end: max(" + least + ", var(--message-room, 0px))")
	}
	return []css.GlobalRule{
		css.Global(css.LayerWhen, drawer, room("var(--fw-pad-inset-lg)")),
		css.Global(css.LayerWhen, viewer, room("max(var(--fw-space-sm), env(safe-area-inset-bottom))")),
		css.Global(css.LayerWhen, middle, room("var(--fw-space-md)")),
		// When a dialog's height is squeezed by a tall message or an open on-screen keyboard, let the
		// dialog itself scroll instead of collapsing its body or letting its buttons overflow onto the message.
		css.Global(css.LayerWhen, middle+" > "+openSurface, css.Decls("overflow-y: auto; overscroll-behavior: contain")),
		css.GlobalMedia(css.LayerWhen, ds.BelowMD, middle+" > "+openSurface, css.Decls("padding: min(var(--fw-pad-inset-lg), 5vw)")),
		css.GlobalMedia(css.LayerWhen, ds.BelowMD, ":root:has([data-toast-width] [data-tone]) "+middle+" > "+openSurface+" > div:nth-child(2)", css.Decls("flex: 1 0 auto; overflow-y: visible")),
		css.GlobalMedia(css.LayerWhen, ds.Short, middle+" > "+openSurface+" > div:nth-child(2)", css.Decls("flex: 1 0 auto; overflow-y: visible")),
		css.Global(css.LayerWhen, page, room("var(--fw-space-lg)")),
		// With a pinned dock the message sits above it, so the room belongs before the dock rather than after it.
		css.Global(css.LayerWhen, pinned, css.Decls("margin-block-start: var(--message-room, 0px)")),
		// Keep what takes the focus or is scrolled into view clear of a message.
		css.Global(css.LayerWhen, ":is("+drawer+", "+viewer+", "+middle+")", css.Decls("scroll-padding-bottom: var(--message-room, 0px)")),
		css.Global(css.LayerWhen, `:root:not(:has(`+pinned+`, `+flow+`))`, css.Decls("scroll-padding-bottom: calc("+bottomBarRoom+" + max(var(--fw-space-sm), var(--message-room, 0px)))")),
		css.Global(css.LayerWhen, `[data-page]:has(`+pinned+`) `+beside, css.Decls("scroll-margin-bottom: calc(var(--dock, 0px) + 3 * var(--fw-space-sm) + var(--fw-space-xs) + var(--message-room, 0px))")),
		// A dock that rests in the page covers nothing. Room for it would be more than a small screen with large
		// text has, and the browser would put what takes the focus behind the header.
		css.Global(css.LayerWhen, `[data-page]:has(`+pinned+`[data-crowded="true"]) `+beside, css.Decls(rests)),
		css.GlobalMedia(css.LayerWhen, "(max-height: 34rem)", `[data-page]:has(`+pinned+`) `+beside, css.Decls(rests)),
		css.GlobalMedia(css.LayerWhen, "(max-width: 20rem)", `[data-page]:has(`+pinned+`) `+beside, css.Decls(rests)),
		css.Global(css.LayerWhen, `:root [data-page] > `+pinned+` :is(a, button)`, css.Decls("scroll-margin-bottom: 0")),
		css.Global(css.LayerWhen, `:root:not(:has(`+modal+`, `+pinned+`)) `+flow, css.Decls("position: relative; inset: auto; width: auto; max-width: none; margin-block-start: calc(-1 * var(--w-bottom-bar-space, 0rem)); padding-inline: var(--fw-space-md); padding-block-end: calc(var(--w-bottom-bar-space, 0rem) + var(--fw-space-md)); box-sizing: border-box")),
		css.GlobalMedia(css.LayerWhen, moving, ":is("+drawer+", "+viewer+", "+middle+", "+page+")", css.Decls("transition: padding-block-end"+how)),
		css.GlobalMedia(css.LayerWhen, moving, pinned, css.Decls("transition: margin-block-start"+how)),
		// A message that floated over the page left half a button sticking out from under it. It has a strip of its
		// own instead, as the bottom bar has: the page ends above it, and scrolls clear of it.
		css.Global(css.LayerWhen, strip, css.Decls("inset-inline: var(--page-start, 0px) 0; bottom: calc(var(--fw-inset-toast, 0px) + var(--w-bottom-bar-space, var(--cf-safe-bottom, 0px))); width: auto; max-width: none; align-items: flex-end; box-sizing: border-box; padding: var(--fw-space-2xs) max(var(--fw-space-md), var(--cf-safe-right, 0px)) var(--fw-space-2xs) max(var(--fw-space-md), var(--cf-safe-left, 0px)); border-block-start: var(--fw-line-default); background: var(--fw-surface-alt); pointer-events: auto")),
		// The room of a dock is measured from a message that keeps clear of the edge.
		css.Global(css.LayerWhen, `:root:has(`+pinned+`:not([data-crowded="true"])) [data-toast-width]:not([data-flow="true"])`, css.Decls("margin-block-end: var(--fw-space-sm)")),
		css.Global(css.LayerWhen, strip+" > *", css.Decls("inline-size: min(100%, var(--fw-size-panel))")),
		css.Global(css.LayerWhen, strip+" [data-tone]", css.Decls("border-block: 0; border-inline-end: 0; border-radius: 0; padding-block: var(--fw-space-2xs); background: transparent; box-shadow: none")),
		css.Global(css.LayerWhen, open, css.Decls("--fw-inset-toast: 0rem; --w-bottom-bar-space: 0rem")),
		css.GlobalMedia(css.LayerWhen, moving, `[data-toast-width]:not([data-flow="true"])`, css.Decls("transition: bottom"+how)),
		// Cap tall floating toasts so their action button stays reachable inside the viewport.
		css.Global(css.LayerWhen, `[data-toast-width]:not([data-flow="true"]) [data-tone]`, css.Decls("max-block-size: min(40vh, 16rem); overflow-y: auto")),
		// On a phone several messages would leave no room for the question itself. The older ones come back
		// when it is answered, and Activity has the Undo of all of them.
		css.GlobalMedia(css.LayerWhen, ds.BelowMD, open+" > :not(:last-child)", css.Decls("display: none")),
	}
}
