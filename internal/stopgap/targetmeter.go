// SPDX-License-Identifier: MIT

package stopgap

import (
	"context"
	"math"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// TargetMeterOpts parameterises TargetMeter.
type TargetMeterOpts struct {
	kit.Common
	Label kit.Text
	Value rx.Getter[float64]
	Max   float64 // 100 when unset
	// Target is where the tick goes, such as how far through the month today is.
	// Nil draws no tick.
	Target rx.Getter[float64]
	// TargetText says what the tick means, such as "Day 12 of 30". It is shown
	// under the bar, because a tick alone says nothing to a screen reader.
	TargetText kit.Text
	// ValueText is the reading in words, such as "$420 of $300". It must carry
	// any overshoot, because the bar stops at Max.
	ValueText kit.Text
	Tone      rx.Getter[widgets.Tone] // neutral when nil
}

var (
	meterTrack = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; height: var(--fw-space-xs); border-radius: var(--fw-radius-full); background: var(--fw-surface-alt)"))
	}}
	meterFill = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block: 0; inset-inline-start: 0; width: var(--c-value); border-radius: inherit; background: var(--fw-blue)"),
			css.AttrSel(`[data-tone="success"]`, css.Decls("background: var(--fw-emerald)")),
			css.AttrSel(`[data-tone="warning"]`, css.Decls("background: var(--fw-amber)")),
			css.AttrSel(`[data-tone="danger"]`, css.Decls("background: var(--fw-rose)")))
	}}
	meterTick = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block: calc(-1 * var(--fw-space-2xs)); inset-inline-start: var(--c-target); width: var(--fw-border-width-strong); background: var(--fw-fg)"))
	}}
)

// TargetMeter is a meter with a tick on its track for where the value should be by
// now: budget spent against how far through the month it is.
//
// Stands in for monstercameron/GoWebFrameWidgets#180.
func TargetMeter(ctx context.Context, o TargetMeterOpts) h.Node {
	limit := o.Max
	if !(limit > 0) || math.IsInf(limit, 0) {
		limit = 100
	}
	value := func(t *rx.Track) float64 {
		if o.Value == nil {
			return 0
		}
		return clamp(o.Value(t), limit)
	}
	id := o.ElementID(ctx, "targetmeter")
	fill := []h.Item{meterFill.Sheet(), css.BindPercent("--c-value", func(t *rx.Track) float64 { return value(t) / limit * 100 })}
	if o.Tone != nil {
		fill = append(fill, h.BindAttr("data-tone", func(t *rx.Track) string { return string(o.Tone(t)) }))
	}
	track := []h.Item{meterTrack.Sheet(), h.ID(id), h.Role("meter"), h.Aria("labelledby", id+"-label"),
		h.Aria("valuemin", "0"), h.Aria("valuemax", number(limit)),
		h.BindAttr("aria-valuenow", func(t *rx.Track) string { return number(value(t)) }),
		h.Div(fill...)}
	if !o.ValueText.Zero() {
		track = append(track, o.ValueText.Attr(ctx, "aria-valuetext"))
	}
	if o.Target != nil {
		track = append(track, h.Div(meterTick.Sheet(), h.Data("target", ""),
			css.BindPercent("--c-target", func(t *rx.Track) float64 { return clamp(o.Target(t), limit) / limit * 100 })))
	}
	if !o.TargetText.Zero() {
		track = append(track, h.Aria("describedby", id+"-target"))
	}
	track = append(track, o.Attrs...)
	out := []h.Item{ds.ColTight, h.Div(ds.RowBetween, h.Span(ds.Soft, h.ID(id+"-label"), o.Label.Node(ctx)), h.Span(ds.TNum, h.Aria("hidden", "true"), o.ValueText.Node(ctx))), h.Div(track...)}
	if !o.TargetText.Zero() {
		out = append(out, h.P(ds.Muted, h.ID(id+"-target"), o.TargetText.Node(ctx)))
	}
	return h.Div(out...)
}

// clamp keeps v in 0..limit. A value that is not a number reads as 0.
func clamp(v, limit float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return min(max(v, 0), limit)
}

func number(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
