// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/graphics"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// StopState says how far a stop of a path is.
type StopState string

const (
	StopOpen    StopState = "open"
	StopDone    StopState = "done"
	StopUnclear StopState = "unclear" // it cannot be judged
)

// PathStop is one step of a plan.
type PathStop struct {
	ID, Name string
	// Note is what can be said about it now, such as "3 of 6 months are there".
	Note  string
	State StopState
}

// PathPicture draws a plan as a path with its stops: in ink up to the present one, dashed after it. A
// stop may be done before its turn. here is the id of the present one, which is read out at rest.
func PathPicture(stops rx.Getter[[]PathStop], here rx.Getter[string]) Picture {
	p := &walk{stops: stops, here: here, words: context.Background()}
	return Picture{parts: p.parts, rest: here, draw: p.draw, list: kit.Msg("web.picture.steps"),
		columns: [3]kit.Text{kit.Msg("web.picture.step"), kit.Msg("web.picture.step.name"), kit.Msg("web.picture.step.state")}, begin: func(ctx context.Context) { p.words = ctx }}
}

type walk struct {
	stops rx.Getter[[]PathStop]
	here  rx.Getter[string]
	words context.Context
}

func (p *walk) place(i, n int) float64 { return (float64(i) + 0.5) / float64(max(n, 1)) }

func (p *walk) parts(t *rx.Track) []PicturePart {
	stops := p.stops(t)
	out := make([]PicturePart, len(stops))
	for i, stop := range stops {
		tone := Plain
		if stop.State == StopDone {
			tone = Good
		}
		out[i] = PicturePart{ID: stop.ID, Name: i18n.T(p.words, "web.picture.stop", i18n.Str("n", strconv.Itoa(i+1)), i18n.Str("all", strconv.Itoa(len(stops)))),
			Value: stop.Name, Tone: tone, Note: p.said(stop), at: p.place(i, len(stops))}
	}
	return out
}

// said is the state in words, with the note.
func (p *walk) said(stop PathStop) string {
	text := i18n.T(p.words, "web.picture.stop."+string(stop.State))
	if stop.Note != "" {
		text += ". " + stop.Note
	}
	return text
}

// at is how far along the present stop is, from 0 to 1.
func (p *walk) at(t *rx.Track) float64 {
	stops, here := p.stops(t), p.here(t)
	i := slices.IndexFunc(stops, func(s PathStop) bool { return s.ID == here })
	if i < 0 {
		return 0
	}
	return p.place(i, len(stops))
}

var (
	// With large letters on a phone the stops are only as large as leaves a gap between them.
	pathStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("--ink: var(--fw-chart-1); --stop: min(1.75rem, calc((100cqi - 2 * var(--piece-inset, 0px)) / var(--stops, 1) - 0.0625rem)); position: relative; padding-block: var(--fw-space-md) var(--fw-space-xs)"))
	}}
	pathRoad = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-inline: 0; inset-block-start: calc(var(--fw-space-md) + var(--stop) / 2); height: 0; border-block-start: 0.1875rem dotted var(--fw-border-strong); margin-block-start: -0.09375rem"))
	}}
	pathDone = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-inline: 0; inset-block-start: calc(var(--fw-space-md) + var(--stop) / 2 - 0.1875rem); height: 0.375rem; transform-origin: 0 50%; scale: var(--far) 1; background: var(--ink)"),
			css.Media("(prefers-reduced-motion: no-preference)", css.Transition("scale var(--fw-duration-long) var(--fw-ease-out)")))
	}}
	pathStops = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; display: grid; grid-auto-flow: column; grid-auto-columns: minmax(0, 1fr); margin: 0; padding: 0; list-style: none"))
	}}
	pathStop = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; justify-items: center; align-content: start; gap: var(--fw-space-xs); min-width: 0; padding-inline: var(--fw-space-3xs, 0.125rem); font-size: var(--fw-text-sm); line-height: var(--fw-leading-tight); text-align: center; color: var(--fw-fg-soft)"),
			css.AttrSel(`[data-here="true"]`, css.Decls("--ring: var(--fw-blue); --mark: var(--fw-blue); font-weight: var(--fw-weight-semibold); color: var(--fw-fg)")),
			css.AttrSel(`[data-state="done"]`, css.Decls("--fill: var(--ink); --ring: var(--ink); --mark: var(--fw-surface-elev)")))
	}}
	pathMark = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; place-items: center; box-sizing: border-box; width: var(--stop); height: var(--stop); border: 0.1875rem solid var(--ring, var(--fw-border-strong)); border-radius: var(--fw-radius-full); background: var(--fill, var(--fw-surface-elev)); font-weight: var(--fw-weight-bold); line-height: 1; color: var(--mark, var(--fw-fg-soft))"))
	}}
	pathTick = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("width: 60%; height: 60%; fill: none; stroke: currentColor; stroke-width: 3; stroke-linecap: round; stroke-linejoin: round"))
	}}
	// Below 60rem the nine stops do not leave enough width for whole words without breaking them.
	// The line that reads out already says their names.
	pathName = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: none; word-break: normal; overflow-wrap: break-word"), css.Container("(min-width: 60rem)", css.Decls("display: block")))
	}}
	// The present stop has a halo, which goes along to the next one.
	pathHalo = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block-start: calc(var(--fw-space-md) + var(--stop) / 2); inset-inline-start: 0; box-sizing: border-box; width: calc(var(--stop) * 1.6); height: calc(var(--stop) * 1.6); margin: calc(var(--stop) * -0.8); border: 0.125rem solid var(--fw-blue); border-radius: var(--fw-radius-full)"))
	}}
)

func (p *walk) draw(ctx context.Context, s *stage) h.Node {
	v := visitOf(ctx)
	first := v.first(s.name + " path")
	far := func(t *rx.Track) string { return percent(p.at(t)) }
	road := h.Div(pathDone.Sheet(), css.BindProp("--far", far), h.OnMount(func(ctx context.Context, el *h.ElRef) {
		if first && v.moves(el) {
			newMover(ctx, el).play(movement{wait: drawWait, time: drawTime, ease: easeInOut, frames: []graphics.Keyframe{{"scale": "0 1"}, {"scale": far(rx.Untracked()) + " 1"}}}, nil)
		}
	}))
	return h.Div(pathStyle.Sheet(), h.Data("path", ""), css.BindProp("--stops", func(t *rx.Track) string { return strconv.Itoa(max(1, len(p.stops(t)))) }),
		h.Div(h.Aria("hidden", "true"), h.Div(pathRoad.Sheet()), road,
			h.If(func(t *rx.Track) bool { return p.at(t) > 0 }, func(context.Context) h.Node {
				return h.Div(layerPlace.Sheet(), placed(p.at, rx.Const(0.0)), h.Div(pathHalo.Sheet()))
			}),
			h.Ol(pathStops.Sheet(), h.ForSlice(p.stops, func(stop PathStop) string { return stop.ID }, func(a, b PathStop) bool { return a == b }, func(_ context.Context, item rx.Read[PathStop], _ rx.Read[int]) h.Node {
				return p.stop(item)
			}))), s.reader())
}

func (p *walk) stop(item rx.Read[PathStop]) h.Node {
	state := func(t *rx.Track) string { return string(item.Get(t).State) }
	return h.Li(pathStop.Sheet(), h.BindAttr("data-state", state), h.BindAttr("data-here", func(t *rx.Track) string { return boolText(p.here(t) == item.Get(t).ID) }),
		h.Span(pathMark.Sheet(), h.Key(state, func(_ context.Context, now string) h.Node {
			switch StopState(now) {
			case StopDone:
				return h.Svg(pathTick.Sheet(), h.Attr("viewBox", "0 0 16 16"), h.Attr("focusable", "false"), h.Path(h.Attr("d", "M2.5 8.5 6.5 12.5 13.5 4")))
			case StopUnclear:
				return h.T("?")
			}
			return h.Fragment()
		})),
		h.Span(pathName.Sheet(), h.Data("path-name", ""), h.Text(func(t *rx.Track) string { return item.Get(t).Name })))
}
