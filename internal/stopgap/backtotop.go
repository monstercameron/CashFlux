// SPDX-License-Identifier: MIT

package stopgap

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// BackToTop is a button that appears once the reader has scrolled down. Make one
// per scrolling page, put Top first in the scrolling content and Button anywhere.
// It follows whichever element scrolls, the window or a pane.
//
// Stands in for monstercameron/GoWebFrameWidgets#184.
type BackToTop struct {
	top     *h.ElRef
	near    *rx.Signal[bool]
	settled *rx.Signal[bool]
	calm    rx.Getter[bool]
}

const (
	// nearTop is how far down still counts as the top of the page.
	nearTop = "320px 0px 0px 0px"
	// settleDelay gives the browser time for its first report, so that the button
	// does not flash on a page that opens at the top.
	settleDelay = 250 * time.Millisecond
)

var (
	backToTopMark = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: block; height: 1px; margin-bottom: -1px; outline: none"))
	}}
	backToTopSpot = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: fixed; inset-inline-end: max(var(--fw-space-md), env(safe-area-inset-right)); bottom: calc(var(--fw-space-md) + env(safe-area-inset-bottom)); z-index: var(--fw-z-sticky)"),
			// Clear of a BottomBar, which phones have.
			css.Media(ds.BelowMD, css.Decls("bottom: calc(var(--fw-touch-target) + var(--fw-space-xl) + env(safe-area-inset-bottom))")))
	}}
)

// NewBackToTop returns the button's state.
func NewBackToTop(ctx context.Context) *BackToTop {
	return &BackToTop{top: &h.ElRef{}, near: rx.New(false), settled: rx.New(false), calm: observers.ReducedMotion(ctx)}
}

// Top marks the start of the scrolling content.
func (b *BackToTop) Top() h.Node {
	return h.Div(backToTopMark.Sheet(), h.TabIndex(-1), h.Ref(b.top), h.OnMount(func(ctx context.Context, _ *h.ElRef) {
		entry := observers.ObserveIntersection(ctx, observable(b.top), observers.IntersectionOpts{RootMargin: nearTop})
		rx.WatchSync(ctx, func(t *rx.Track) {
			near := entry(t).IsIntersecting
			b.near.Set(near)
			if near {
				b.settled.Set(true)
			}
		})
		rx.After(ctx, settleDelay, func() { b.settled.Set(true) })
	}))
}

// Shown reports whether the button is on screen.
func (b *BackToTop) Shown(t *rx.Track) bool {
	near, settled := b.near.Get(t), b.settled.Get(t)
	return settled && !near
}

// Button renders the button while the page is scrolled down.
func (b *BackToTop) Button(ctx context.Context, label kit.Text) h.Node {
	return h.If(b.Shown, func(ctx context.Context) h.Node {
		return h.Div(backToTopSpot.Sheet(), kit.Button(ctx, kit.ButtonOpts{
			Label: label, Icon: "↑", IconOnly: true, Variant: kit.Secondary,
			OnClick: func() { scrollTo(b.top, b.calm) },
		}))
	})
}
