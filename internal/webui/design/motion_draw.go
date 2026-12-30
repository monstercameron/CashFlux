// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/graphics"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// Drawn draws a picture from the start to the end of its time when the page is opened: a chart of
// Widgets, or one of our own. The picture itself does not move. A window opens over it.
func Drawn(ctx context.Context, name string, picture func(context.Context) h.Node) h.Node {
	return opened(ctx, name, picture(ctx))
}

var (
	windowStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("min-width: 0"), css.AttrSel(`[data-opening="true"]`, css.Decls("overflow: clip")))
	}}
	viewStyle = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("min-width: 0; height: 100%")) }}
)

// opened slides a window over its contents and the contents back by as much, so that they stand
// still while more and more of them can be seen. That needs no layout and no mask. What is drawn again
// stands there at once, in the same two boxes.
func opened(ctx context.Context, name string, items ...h.Item) h.Node {
	v := visitOf(ctx)
	if !v.first(name) {
		return h.Div(windowStyle.Sheet(), h.Div(append(items, viewStyle.Sheet())...))
	}
	slide := func(ctx context.Context, el *h.ElRef, from string, then func()) {
		newMover(ctx, el).play(movement{frames: []graphics.Keyframe{{"translate": from}, {"translate": "0"}}, wait: drawWait, time: drawTime, ease: easeInOut}, then)
	}
	view := append(items, viewStyle.Sheet(), h.OnMount(func(ctx context.Context, view *h.ElRef) {
		if v.moves(view) {
			slide(ctx, view, "100%", nil)
		}
	}))
	return h.Div(windowStyle.Sheet(), h.Div(view...), h.OnMount(func(ctx context.Context, window *h.ElRef) {
		if v.moves(window) {
			window.SetData("opening", "true")
			slide(ctx, window, "-100%", func() { window.SetData("opening", "false") })
		}
	}))
}

// glide returns numbers that go from their old values to the new ones in the time a change takes.
// moves says whether they may; numbers of another count jump, because there is nothing between. They
// arrive in time also when the browser drops frames, or draws none because the page is hidden: a frame
// counts for 50 ms at most, so a clock of its own ends the movement.
func (m *motions) glide(ctx context.Context, moves func() bool, target rx.Getter[[]float64]) rx.Getter[[]float64] {
	return m.travel(ctx, moves, target, nil)
}

// travel is glide, with what turns the old numbers into as many as there are new ones. Nil: another
// count jumps.
func (m *motions) travel(ctx context.Context, moves func() bool, target rx.Getter[[]float64], match func(from []float64, count int) []float64) rx.Getter[[]float64] {
	shown := rx.NewEqual(target(rx.Untracked()), slices.Equal[[]float64])
	var stop guarded[func()]
	halt := func() {
		if cancel := stop.swap(nil); cancel != nil {
			cancel()
		}
	}
	rx.OnCleanup(ctx, halt)
	rx.WatchSync(ctx, func(t *rx.Track) {
		to := target(t)
		from := shown.Peek()
		halt()
		if slices.Equal(from, to) {
			return
		}
		if len(from) != len(to) && match != nil {
			from = match(from, len(to))
		}
		if len(from) != len(to) || !moves() {
			shown.Set(to)
			return
		}
		passed := 0.0
		leave := m.frames.Subscribe(func(dt float64) bool {
			passed += dt / float64(changeTime.Milliseconds())
			if passed >= 1 {
				shown.Set(to)
				return false
			}
			left := (1 - passed) * (1 - passed) * (1 - passed)
			now := make([]float64, len(to))
			for i := range to {
				now[i] = to[i] + (from[i]-to[i])*left
			}
			shown.Set(now)
			return true
		})
		end := rx.After(ctx, changeTime, func() {
			leave()
			shown.Set(to)
		})
		stop.set(func() { leave(); end() })
	})
	return shown.Get
}
