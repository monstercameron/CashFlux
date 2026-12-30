// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/stopgap"
)

// isNear is stopgap.NearWindow. Tests replace it, because off the browser everything is near.
var isNear = stopgap.NearWindow

// BelowOnPhone is for a part that stands well below the window when a page opens on a phone, such as the
// second and third panel of Home. There the page does not wait for it: it comes when somebody scrolls close
// to it, or when the page has been still for a moment. lines is about how high it is. A wide window shows
// it, and draws it at once.
func BelowOnPhone(ctx context.Context, lines int, build func(context.Context) h.Node) h.Node {
	if !observers.MatchMedia(ctx, ds.BelowMD)(rx.Untracked()) {
		return build(ctx)
	}
	return atRest(ctx, h.Group(tileRoom.Sheet(), css.BindProp("--room", rx.Const(strconv.Itoa(max(lines, 1))+"lh"))), build)
}

// atRest builds what stands below a long list. Nobody sees it when the page opens, so the page does not
// wait for it: it comes as soon as somebody scrolls close to it, and otherwise like the rows below the
// window, once the page has been still for a moment, for screen readers and the search of the browser.
// Until then room, which gives an element its height, keeps its place.
func atRest(ctx context.Context, room h.Item, build func(context.Context) h.Node) h.Node {
	if rowMountPace.idleDelay <= 0 || hasURLHash() { // a link may lead into it
		return build(ctx)
	}
	here := rx.New(false)
	show := func() {
		if ctx.Err() == nil {
			here.Set(true)
		}
	}
	rest, idle := &restAfterTouch{resume: show, slice: show}, &pacer{}
	idle.after(ctx, rowMountPace.idleDelay, func() {
		if !rest.resting() { // it comes after the rest otherwise
			show()
		}
	})
	context.AfterFunc(ctx, idle.stop)
	return h.IfElse(here.Get, build, func(context.Context) h.Node {
		return h.Div(room, h.Data("at-rest", ""), h.Aria("hidden", "true"),
			h.OnWindow("beforeprint", func(h.Event) { show() }),
			h.OnWindow("hashchange", func(h.Event) { show() }),
			h.OnWindow("pointerdown", func(h.Event) { rest.touch() }, h.Capture()),
			h.OnWindow("keydown", func(e h.Event) {
				rest.touch()
				if (e.CtrlKey() || e.MetaKey()) && !e.AltKey() && (e.Key() == "f" || e.Key() == "F") {
					show()
				}
			}, h.Capture()),
			h.OnMount(func(ctx context.Context, el *h.ElRef) {
				stopgap.AfterFirstPaint(ctx, func() {
					seen := isNear(ctx, el, rowNearWindow)
					rx.WatchSync(ctx, func(t *rx.Track) {
						if seen(t) {
							show()
						}
					})
				})
			}))
	})
}
