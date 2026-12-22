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

// Meter is a bar under the row: how much of a target is reached, in percent. Marker, from 1 to 100,
// is where it should be by now; 0 draws none. MarkerText says what the marker means, such as
// "Day 22 of 31".
type Meter struct {
	Percent, Marker int
	MarkerText      string
	Tone            Tone
}

var (
	meterStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; height: var(--fw-space-xs); border-radius: var(--fw-radius-full); background: var(--fw-surface-alt)"))
	}}
	// The neutral bar is in ink: violet is for things to act on.
	meterFill = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block: 0; inset-inline-start: 0; width: var(--c-value); border-radius: inherit; background: var(--fw-border-strong)"),
			css.AttrSel(`[data-tone="good"]`, css.Decls("background: var(--fw-emerald)")),
			css.AttrSel(`[data-tone="watch"]`, css.Decls("background: var(--fw-amber)")),
			css.AttrSel(`[data-tone="bad"]`, css.Decls("background: var(--fw-signal, var(--fw-red))")))
	}}
	meterMarker = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block: calc(-1 * var(--fw-space-2xs)); inset-inline-start: var(--c-marker); width: var(--fw-border-width-strong); background: var(--fw-fg)"))
	}}
)

// meter draws a Meter. The bar stops at its end, so the words around it carry any overshoot, and
// labelledBy is the id of the text that names it.
func meter(m rx.Getter[Meter], id, labelledBy string) h.Node {
	percent := func(pick func(Meter) int) rx.Getter[float64] {
		return func(t *rx.Track) float64 { return float64(barPercent(pick(m(t)))) }
	}
	marked := func(t *rx.Track) bool { return m(t).Marker > 0 }
	return h.Div(meterStyle.Sheet(), h.ID(id), h.Role("meter"), h.Aria("labelledby", labelledBy),
		h.Aria("valuemin", "0"), h.Aria("valuemax", "100"),
		h.BindAttr("aria-valuenow", func(t *rx.Track) string { return strconv.Itoa(barPercent(m(t).Percent)) }),
		h.BindAttr("aria-valuetext", func(t *rx.Track) string { return strconv.Itoa(m(t).Percent) + "%" }),
		h.BindAttr("aria-description", func(t *rx.Track) string { return m(t).MarkerText }),
		h.BindAttr("title", func(t *rx.Track) string { return m(t).MarkerText }),
		h.Div(meterFill.Sheet(), h.BindAttr("data-tone", func(t *rx.Track) string { return string(m(t).Tone) }),
			css.BindPercent("--c-value", percent(func(m Meter) int { return m.Percent }))),
		h.If(marked, func(context.Context) h.Node {
			return h.Div(meterMarker.Sheet(), h.Data("marker", ""), css.BindPercent("--c-marker", percent(func(m Meter) int { return m.Marker })))
		}))
}

func barPercent(percent int) int { return min(max(percent, 0), 100) }
