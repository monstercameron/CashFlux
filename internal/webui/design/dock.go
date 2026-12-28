// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"fmt"
	"strconv"
	"sync"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// DockOpts is what a long page keeps in sight on a phone: where the person is, such as the sum that is
// left, and the one main button. It lies above the bottom bar while the page scrolls. While somebody
// types on a touch screen it lies at the end of the page, so that it never hides the field.
type DockOpts struct {
	// Words are short: with large text there is no room for them when they and the button together would
	// take more than a third of the screen.
	Words rx.Getter[[]Sentence]
	Main  widgets.Action
	// When shows the dock only while it is true. Nil shows it always.
	When rx.Getter[bool]
	// Inside says that the page draws a DockPart where the dock belongs on a wide screen. Without it the
	// dock stands at the end of the page there.
	Inside bool
}

// dockShare is the part of the height of the screen that the dock may take: one third.
const dockShare = 3

var (
	dockStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--fw-space-xs) var(--fw-space-md); box-sizing: border-box; max-inline-size: 100%; min-inline-size: 0"),
			css.AttrSel(`[data-pinned="true"]`, css.Decls("position: sticky; inset-block-end: calc(var(--w-bottom-bar-space, env(safe-area-inset-bottom)) + var(--fw-space-xs)); z-index: var(--fw-z-sticky); box-sizing: border-box; padding: var(--fw-space-sm) var(--fw-space-md); border: var(--fw-line-subtle); border-radius: var(--fw-radius-md); background: var(--fw-surface-elev); box-shadow: var(--fw-shadow-md)")))
	}}
	// Words without room are measured on, so that they come back when there is some.
	dockWords = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("flex: 1 1 8rem; min-width: 0; margin: 0; color: var(--fw-fg); font-variant-numeric: tabular-nums lining-nums; line-height: var(--fw-leading-tight)"),
			css.AttrSel(`[data-crowded="true"]`, css.Decls("position: absolute; inset-inline: var(--fw-space-md); visibility: hidden")))
	}}
	dockButton = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); flex: 0 0 auto; min-width: 0; max-width: 100%; box-sizing: border-box"), css.AttrSel(`[data-crowded="true"]`, css.Decls("flex: 1 1 auto")))
	}}
)

// barHeight is how high the header is. With large text it takes two lines on a phone.
const (
	barHeight     = "var(--bar-height, var(--fw-size-bar))"
	bottomBarRoom = "max(var(--w-bottom-bar-space, 0rem), var(--bottom-bar-height, 0px))"
)

// BarHeight measures the header of the app, so that nothing scrolls to a place behind it.
func BarHeight(ctx context.Context) h.Item { return heightOf(Use(ctx).bar) }

// BarEndWidth measures the trailing controls of the app bar so the fixed page title stops clear of them.
func BarEndWidth(ctx context.Context) h.Item {
	width := Use(ctx).barEnd
	return h.OnMount(func(ctx context.Context, el *h.ElRef) {
		size := observers.ElementSize(ctx, el)
		rx.WatchSync(ctx, func(t *rx.Track) {
			now := size(t).Width
			if rect := el.BoundingRect().Width; rect > 0 {
				now = rect
			}
			if now > 0 {
				width.Set(now)
			}
		})
	})
}

// BottomBarHeight measures the bottom bar on a phone, so that a pinned dock and :root
// scroll-padding-bottom know how much room is left.
func BottomBarHeight(ctx context.Context) h.Item {
	bottom := Use(ctx).bottom
	return h.OnMount(func(ctx context.Context, el *h.ElRef) {
		size := observers.ElementSize(ctx, el)
		rx.OnCleanup(ctx, func() { bottom.Set(0) })
		rx.WatchSync(ctx, func(t *rx.Track) {
			now := size(t).Height
			if rect := el.BoundingRect().Height; rect > 0 {
				now = rect
			}
			bottom.Set(now)
		})
	})
}

// dockCrowded reports whether the full dock (words and button) would take more than one third of the
// vertical room left between the sticky header and the bottom bar.
func dockCrowded(words, button, bar, bottom, screen float64) bool {
	if screen <= 0 {
		return false
	}
	room := screen
	if bar > 0 {
		room -= bar + ds.Pixels("--fw-border-width")
	}
	if bottom > 0 {
		room -= bottom + ds.Pixels("--fw-border-width")
	}
	if room <= 0 {
		return true
	}
	return dockShare*(words+button+4*ds.Pixels("--fw-space-sm")) > room
}

// dockRules keep what has the focus clear of the header, the bottom bar and the dock, and messages above
// the last two.
func dockRules() []css.GlobalRule {
	const (
		pinned = `[data-dock][data-pinned="true"]`
		header = "calc(" + barHeight + " + var(--fw-space-sm))"
		typing = `:is(textarea, input:not([type="checkbox"], [type="radio"], [type="range"], [type="file"], [type="button"], [type="submit"])):focus`
	)
	return append([]css.GlobalRule{
		css.Global(css.LayerBase, ":root", css.Decls("scroll-padding-top: "+header)),
		// What is in the header is always in sight, so the page has no need to scroll for it.
		css.Global(css.LayerWhen, `header[data-sticky="true"] :is(a, button)`, css.Decls("scroll-margin-top: calc(-1 * "+header+")")),
		// Widgets keeps this room itself for what a link jumps to and for the fields of a form. In a page
		// that would be twice the room. A drawer scrolls by itself, so its fields keep theirs.
		css.Global(css.LayerWhen, `[data-page] :is(:target, [data-span]):not([role="dialog"] *)`, css.Decls("scroll-margin-top: 0")),
		css.GlobalMedia(css.LayerBase, ds.BelowMD, ":root", css.Decls("scroll-padding-bottom: calc("+bottomBarRoom+" + var(--fw-space-sm))")),
		css.Global(css.LayerWhen, `[data-page]:has(`+pinned+`) :is(a, button, input, select, textarea, summary, [tabindex])`, css.Decls("scroll-margin-bottom: calc(var(--dock, 0px) + 2 * var(--fw-space-sm) + var(--fw-space-xs))")),
		css.Global(css.LayerWhen, `[data-page] > `+pinned+` :is(a, button)`, css.Decls("scroll-margin-bottom: 0")),
		css.Global(css.LayerWhen, `[data-dock] :is(button, a)`, css.Decls("min-inline-size: 0; max-inline-size: 100%; box-sizing: border-box; white-space: normal; overflow-wrap: normal; word-break: normal; text-align: center; padding-inline: min(var(--fw-space-md), 4vw)")),
		css.Global(css.LayerWhen, pinned+`[data-crowded="true"]`, css.Decls("position: static; inset-block-end: auto")),
		css.GlobalMedia(css.LayerWhen, "(max-height: 34rem)", pinned, css.Decls("position: static; inset-block-end: auto")),
		css.GlobalMedia(css.LayerWhen, "(max-width: 20rem)", pinned, css.Decls("position: static; inset-block-end: auto")),
		// Nothing tells a page of ours where the keyboard of a phone begins; Widgets measures that for a
		// conversation only (monstercameron/GoWebFrameWerks#242). So the dock rests at the end of the page while
		// somebody types.
		css.GlobalMedia(css.LayerWhen, ds.Coarse, `:root:has(`+typing+`) `+pinned, css.Decls("position: relative; inset-block-end: auto")),
		css.Global(css.LayerBase, `body:has(`+pinned+`)`, css.Decls("--fw-inset-toast: var(--dock-room, 4.5rem)")),
	}, editorRules()...)
}

// onPhone says whether the dock stays in sight. A phone on its side is too low for that.
func onPhone(ctx context.Context) rx.Getter[bool] { return observers.MatchMedia(ctx, ds.TallPhone) }

// DockPart is the dock in its place in a page on a wide screen, for DockOpts with Inside. On a phone it
// is not there, because the page keeps the dock in sight.
func DockPart(ctx context.Context, o DockOpts) h.Node {
	phone := onPhone(ctx)
	return h.If(func(t *rx.Track) bool { return !phone(t) }, func(ctx context.Context) h.Node {
		return o.draw(ctx, rx.Const(false), rx.New(0.0))
	})
}

// dock is the last part of a page. The page says with --dock how high it is inside.
func dock(ctx context.Context, o DockOpts) []h.Item {
	phone, height := onPhone(ctx), rx.New(0.0)
	there := func(t *rx.Track) bool { return phone(t) || !o.Inside }
	return []h.Item{
		css.BindProp("--dock", func(t *rx.Track) string { return strconv.FormatFloat(height.Get(t), 'f', -1, 64) + "px" }),
		h.If(there, func(ctx context.Context) h.Node { return o.draw(ctx, phone, height) }),
	}
}

func (o DockOpts) draw(ctx context.Context, pinned rx.Getter[bool], height *rx.Signal[float64]) h.Node {
	shown := func(ctx context.Context) h.Node {
		words, button := rx.New(0.0), rx.New(0.0)
		crowded := crowdedDock(ctx, pinned, words.Get, button.Get)
		rx.OnCleanup(ctx, func() { height.Set(0) })
		// The room for messages above the dock counts only while there is one, so its last height may stay.
		room := Use(ctx).dock
		rx.WatchSync(ctx, func(t *rx.Track) {
			if now := height.Get(t); now > 0 {
				room.Set(now)
			}
		})
		return h.Div(dockStyle.Sheet(), onScreen(), h.Data("dock", ""), h.BindAttr("data-pinned", said(pinned)), h.BindAttr("data-crowded", said(crowded)), heightOf(height),
			h.Div(dockWords.Sheet(), h.BindAttr("data-crowded", said(crowded)), heightOf(words), o.words(ctx)),
			h.Div(dockButton.Sheet(), h.BindAttr("data-crowded", said(crowded)), heightOf(button), mainButton(ctx, o.Main)))
	}
	if o.When == nil {
		return shown(ctx)
	}
	return h.If(o.When, shown)
}

// crowdedDock follows whether a pinned dock takes too much of the screen. It asks for the window once the dock
// has a height: the browser lays out the page to answer, and while a page is built that is work for nothing.
func crowdedDock(ctx context.Context, pinned rx.Getter[bool], words, button rx.Getter[float64]) rx.Getter[bool] {
	r, screen := Use(ctx), sync.OnceValue(func() rx.Getter[observers.SizeEntry] { return windowSize(ctx) })
	return func(t *rx.Track) bool {
		return pinned(t) && button(t) > 0 && dockCrowded(words(t), button(t), r.bar.Get(t), r.bottom.Get(t), screen()(t).Height)
	}
}

// words are not read out as they change: the answer of the page is.
func (o DockOpts) words(ctx context.Context) h.Node {
	language := Tongue(ctx)
	return h.Key(func(t *rx.Track) string { return language(t) + "\x00" + fmt.Sprint(o.Words(t)) }, func(ctx context.Context, _ string) h.Node {
		var lines []h.Item
		for _, sentence := range o.Words(rx.Untracked()) {
			lines = append(lines, h.P(plainStyle.Sheet(), sentence.Nodes(ctx)))
		}
		return h.Fragment(lines...)
	})
}

func said(is rx.Getter[bool]) rx.Getter[string] {
	return func(t *rx.Track) string { return strconv.FormatBool(is(t)) }
}

// heightOf keeps the height of what is inside an element, without its padding. Without a browser it stays as it is.
func heightOf(height *rx.Signal[float64]) h.Item {
	return h.OnMount(func(ctx context.Context, el *h.ElRef) {
		size := observers.ElementSize(ctx, el)
		rx.WatchSync(ctx, func(t *rx.Track) {
			if now := size(t).Height; now > 0 {
				height.Set(now)
			}
		})
	})
}
