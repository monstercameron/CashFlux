// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/graphics"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// Meter is a bar under the row: how much of a target is reached, in percent. Marker, from 1 to 100,
// is where it should be by now; 0 draws none. MarkerText says what the marker means, such as
// "Day 22 of 31".
//
// When the target is a limit, such as that of a budget, set Limit: the bar then has room beyond it,
// with a mark at the limit, and what goes over it is red. A quarter more than the limit fills the
// room.
type Meter struct {
	Percent, Marker int
	Limit           bool
	MarkerText      string
	Tone            Tone
}

// emptyTrack is what is not filled of a bar. It is seen on every surface, in light, dark, and high contrast.
const emptyTrack = "var(--cf-track)"

var (
	meterStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; height: var(--fw-space-xs); border-radius: var(--fw-radius-full); background: "+emptyTrack),
			css.Media(forced, css.Decls("outline: var(--fw-border-width) solid CanvasText")))
	}}
	// The bar moves under a window as wide as the track, so that a change costs the browser no layout.
	meterWindow = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset: 0; transform-origin: 0 50%; border-radius: inherit; overflow: clip"))
	}}
	// The neutral bar is in the ink of its area: violet is for things to act on.
	meterFill = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset: 0; translate: calc(var(--c-value) - 100%) 0; border-radius: inherit; background: "+areaInk),
			css.Media("(prefers-reduced-motion: no-preference)", css.Transition("translate var(--fw-duration-long) var(--fw-ease-out)")),
			css.AttrSel(`[data-tone="good"]`, css.Decls("background: var(--fw-emerald)")),
			css.AttrSel(`[data-tone="watch"]`, css.Decls("background: var(--fw-amber)")),
			css.AttrSel(`[data-tone="bad"]`, css.Decls("background: var(--fw-signal)")))
	}}
	// The track of a bar with a limit ends there. The paper beyond it stays empty until something
	// goes over.
	meterOpen = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.AttrSel(`[data-limit="true"]`, css.Decls("border-radius: 0; background: linear-gradient(to right, "+emptyTrack+" 80%, transparent 80%)")))
	}}
	meterOver = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block: 0; inset-inline-start: 80%; width: var(--c-over); background: var(--fw-signal)"))
	}}
	meterLimit = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block: calc(-1 * var(--fw-space-2xs)); inset-inline-start: 80%; width: var(--fw-border-width-strong); margin-inline-start: calc(-1 * var(--fw-border-width-strong)); background: var(--fw-fg)"))
	}}
	meterMarker = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block: calc(-1 * var(--fw-space-2xs)); inset-inline-start: var(--c-marker); width: var(--fw-border-width-strong); background: var(--fw-fg)"))
	}}
)

// meter draws a Meter. The bar stops at its end, so the words around it carry what goes further, and
// labelledBy is the id of the text that names it.
func meter(m rx.Getter[Meter], id, labelledBy string) h.Node {
	percent := func(pick func(Meter) int) rx.Getter[float64] {
		return func(t *rx.Track) float64 {
			if now := m(t); now.Limit {
				return float64(barPercent(pick(now))) * limitAt
			}
			return float64(barPercent(pick(m(t))))
		}
	}
	limit := func(t *rx.Track) bool { return m(t).Limit }
	marked := func(t *rx.Track) bool { return m(t).Marker > 0 }
	return h.Div(meterStyle.Sheet(), meterOpen.Sheet(), h.BindAttr("data-limit", func(t *rx.Track) string { return boolText(limit(t)) }), h.ID(id), h.Role("meter"), h.Aria("labelledby", labelledBy),
		h.Aria("valuemin", "0"), h.Aria("valuemax", "100"),
		h.BindAttr("aria-valuenow", func(t *rx.Track) string { return strconv.Itoa(barPercent(m(t).Percent)) }),
		h.BindAttr("aria-valuetext", func(t *rx.Track) string { return strconv.Itoa(m(t).Percent) + PercentMark() }),
		h.BindAttr("aria-description", func(t *rx.Track) string { return m(t).MarkerText }),
		h.BindAttr("title", func(t *rx.Track) string { return m(t).MarkerText }),
		h.Div(meterWindow.Sheet(), fills(id), h.Div(meterFill.Sheet(), h.BindAttr("data-tone", func(t *rx.Track) string {
			// Up to the limit it is ink like the others, unless already over at <= 100% (e.g. negative limit).
			if now := m(t); !now.Limit || now.Tone != Bad || now.Percent <= 100 {
				return string(now.Tone)
			}
			return ""
		}),
			css.BindPercent("--c-value", percent(func(m Meter) int { return m.Percent })))),
		h.If(limit, func(context.Context) h.Node {
			return h.Fragment(h.Div(meterOver.Sheet(), h.Data("over", ""), css.BindPercent("--c-over", func(t *rx.Track) float64 {
				if now := m(t); now.Tone == Bad && now.Percent <= 100 {
					return 100 - 100*limitAt
				}
				return meterOverWidth(m(t).Percent)
			})), h.Div(meterLimit.Sheet()))
		}),
		h.If(marked, func(context.Context) h.Node {
			return h.Div(meterMarker.Sheet(), h.Data("marker", ""), css.BindPercent("--c-marker", percent(func(m Meter) int { return m.Marker })))
		}))
}

// meterOverWidth maps overspends asymptotically onto the 20% overflow room so 224% vs 256% stay distinct.
func meterOverWidth(percent int) float64 {
	over := float64(max(percent-100, 0))
	if over <= 0 {
		return 0
	}
	room := 100 - 100*limitAt
	return max(room*over/(over+100), 1)
}

// fills lets a bar fill once, when its page was opened by a link and it is there for the first time.
func fills(id string) h.Item {
	return h.OnMount(func(ctx context.Context, el *h.ElRef) {
		if v := visitOf(ctx); v.first("meter "+id) && v.moves(el) {
			newMover(ctx, el).play(movement{wait: drawWait, time: drawTime, ease: easeOut, frames: []graphics.Keyframe{{"scale": "0 1"}, {"scale": "1 1"}}}, nil)
		}
	})
}

// limitAt is where the limit stands on a bar that has room beyond it.
const limitAt = 0.8

func barPercent(percent int) int { return min(max(percent, 0), 100) }
