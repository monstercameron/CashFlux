// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// Stretch lets people choose a stretch of time on a drawing: by dragging, by pressing its two ends
// one after the other, or with Shift and the arrow keys. Escape takes the choice away.
type Stretch struct {
	// From and To are the chosen days, both of them days of the drawing. Zero: none is chosen.
	From, To rx.Getter[time.Time]
	// Choose gets the new days, the earlier one first, and two zero times when the choice goes away.
	Choose func(from, to time.Time)
}

// twoEnds are the ids of the first and the last part of a stretch.
type twoEnds struct{ from, to string }

// stretching is how somebody chooses a stretch on a stage.
type stretching struct {
	o     Stretch
	stage *stage
	words func(from, to PicturePart) PicturePart
	// shown is the stretch being drawn while the pointer is down. pinned is the first end of one
	// whose second end is still to come.
	shown  *rx.Signal[twoEnds]
	pinned *rx.Signal[string]
	held   string // where the pointer went down
	root   string // where Shift began
}

func (s *stage) stretches(ctx context.Context, o Stretch) {
	s.stretch = &stretching{o: o, stage: s, shown: rx.New(twoEnds{}), pinned: rx.New(""), words: func(from, to PicturePart) PicturePart {
		return PicturePart{ID: "stretch", Name: i18n.T(ctx, "web.picture.stretch", i18n.Str("from", from.Name), i18n.Str("to", to.Name)),
			Value: to.Value, Tone: to.Tone, Note: i18n.T(ctx, "web.picture.before", i18n.Str("amount", from.Value))}
	}}
}

// now is the stretch to draw: the one under the pointer, or the chosen one.
func (s *stretching) now(t *rx.Track) (twoEnds, bool) {
	if e := s.shown.Get(t); e.from != "" {
		return s.ordered(t, e), e.from != e.to
	}
	if pinned := s.pinned.Get(t); pinned != "" {
		at := s.stage.pointed.Get(t)
		if at == "" {
			at = pinned
		}
		return s.ordered(t, twoEnds{pinned, at}), at != pinned
	}
	from, to := s.o.From(t), s.o.To(t)
	if from.IsZero() || to.IsZero() {
		return twoEnds{}, false
	}
	// An address somebody kept can name a day that has left the drawing.
	e := twoEnds{dayID(from), dayID(to)}
	return e, s.index(t, e.from) >= 0 && s.index(t, e.to) >= 0
}

func (s *stretching) index(t *rx.Track, id string) int {
	return slices.IndexFunc(s.stage.parts(t), func(p PicturePart) bool { return p.ID == id })
}

func (s *stretching) ordered(t *rx.Track, e twoEnds) twoEnds {
	if s.index(t, e.from) > s.index(t, e.to) {
		return twoEnds{e.to, e.from}
	}
	return e
}

// stretched reports that a stretch is drawn.
func (s *stage) stretched(t *rx.Track) bool {
	if s.stretch == nil {
		return false
	}
	_, there := s.stretch.now(t)
	return there
}

// part says the stretch in one breath.
func (s *stretching) part(t *rx.Track) (PicturePart, bool) {
	e, there := s.now(t)
	if !there {
		return PicturePart{}, false
	}
	parts, from, to := s.stage.parts(t), s.index(t, e.from), s.index(t, e.to)
	if from < 0 || to < 0 {
		return PicturePart{}, false
	}
	return s.words(parts[from], parts[to]), true
}

func (s *stretching) chosen(t *rx.Track) bool { return !s.o.From(t).IsZero() }

// choose tells the page. It takes the days from the ids of the two ends.
func (s *stretching) choose(e twoEnds) {
	e = s.ordered(rx.Untracked(), e)
	from, err := time.Parse(dayIDLayout, e.from)
	to, err2 := time.Parse(dayIDLayout, e.to)
	if err == nil && err2 == nil && e.from != e.to {
		s.o.Choose(from, to)
	}
}

// clear takes away what is chosen or half chosen, and reports whether there was something.
func (s *stretching) clear() bool {
	half := s.pinned.Peek() != ""
	s.pinned.Set("")
	s.shown.Set(twoEnds{})
	s.root = ""
	if s.chosen(rx.Untracked()) {
		s.o.Choose(time.Time{}, time.Time{})
		return true
	}
	return half
}

// walk moves the arrow keys by one step. With Shift the stretch goes along.
func (s *stretching) walk(shift bool, step func()) {
	before := s.stage.pointed.Peek()
	if before == "" {
		before = s.stage.rest(rx.Untracked())
	}
	step()
	if !shift {
		s.root = ""
		return
	}
	if s.root == "" {
		s.root = before
	}
	s.choose(twoEnds{s.root, s.stage.pointed.Peek()})
}

// listen follows the pointer. point has already put the pointed part right.
func (s *stretching) listen(point func(h.Event)) h.Item {
	at := func() string { return s.stage.pointed.Peek() }
	return h.Group(
		h.OnPointerDown(func(e h.Event) {
			if e.IsPrimaryButton() {
				point(e)
				s.held = at()
			}
		}),
		h.OnPointerMove(func(e h.Event) {
			if s.held == "" {
				return
			}
			point(e)
			if s.shown.Peek().from != "" || at() != s.held {
				s.pinned.Set("")
				s.shown.Set(twoEnds{s.held, at()})
			}
		}),
		h.OnPointerUp(func(h.Event) { s.release(at()) }),
		// The browser takes a finger that moves up or down for scrolling. Then it chooses nothing.
		h.OnPointerCancel(func(h.Event) {
			s.held = ""
			s.shown.Set(twoEnds{})
		}),
		h.OnPointerLeave(func(h.Event) {
			if s.shown.Peek().from != "" {
				s.release(s.shown.Peek().to)
			}
			s.held = ""
		}),
	)
}

// release ends a drag, or takes the press as one end of a stretch.
func (s *stretching) release(at string) {
	held, drawn := s.held, s.shown.Peek()
	s.held = ""
	s.shown.Set(twoEnds{})
	switch pinned := s.pinned.Peek(); {
	case held == "":
	case drawn.from != "":
		s.choose(twoEnds{drawn.from, at})
	case pinned != "" && pinned != at:
		s.pinned.Set("")
		s.choose(twoEnds{pinned, at})
	case s.chosen(rx.Untracked()):
		s.clear()
	default:
		s.pinned.Set(at)
	}
}

// hint says how to choose, and takes the choice away again.
func (s *stretching) hint(ctx context.Context) h.Node {
	return h.IfElse(s.chosen, func(ctx context.Context) h.Node {
		return h.Div(textLinks(rx.Const([]widgets.Action{{ID: "whole", Label: kit.Msg("web.picture.whole"), OnClick: func() { s.clear() }}})))
	}, func(ctx context.Context) h.Node {
		return h.P(stretchHint.Sheet(), h.T(i18n.T(ctx, "web.picture.choose")))
	})
}

var (
	stretchHint = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; font-size: var(--fw-text-sm); color: var(--fw-muted)"))
	}}
	// What is not chosen steps back behind a sheet of thin paper.
	veilStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset: 0; transform-origin: 0 0; scale: var(--part) 1; background: color-mix(in srgb, var(--fw-surface-elev) 72%, transparent); pointer-events: none"),
			css.AttrSel(`[data-end="true"]`, css.Decls("transform-origin: 100% 0")))
	}}
	edgeStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block: 0; inset-inline-start: 0; width: 0; margin-inline-start: calc(-0.5 * var(--fw-border-width-strong)); border-inline-start: var(--fw-border-width-strong) solid var(--fw-blue)"))
	}}
)

// veil covers what lies outside the stretch, and draws its two ends.
func (s *stage) veil(spot spotter) h.Node {
	if s.stretch == nil {
		return h.Fragment()
	}
	end := func(pick func(twoEnds) string) (x, y rx.Getter[float64]) {
		at := func(t *rx.Track) (float64, float64) {
			e, _ := s.stretch.now(t)
			x, y, _ := spot(t, pick(e))
			return x, y
		}
		return func(t *rx.Track) float64 { x, _ := at(t); return x }, func(t *rx.Track) float64 { _, y := at(t); return y }
	}
	edge := func(x, y rx.Getter[float64]) h.Node {
		return h.Fragment(h.Div(layerStill.Sheet(), placedStyle.Sheet(), placed(x, rx.Const(0.0)), h.Div(edgeStyle.Sheet())),
			h.Div(layerStill.Sheet(), placedStyle.Sheet(), placed(x, y), h.Div(dotStyle.Sheet(), h.Data("tone", "chosen"))))
	}
	return h.If(func(t *rx.Track) bool { _, there := s.stretch.now(t); return there }, func(context.Context) h.Node {
		fromX, fromY := end(func(e twoEnds) string { return e.from })
		toX, toY := end(func(e twoEnds) string { return e.to })
		return h.Div(layerStill.Sheet(), h.Aria("hidden", "true"), h.Data("stretch", ""),
			h.Div(veilStyle.Sheet(), css.BindProp("--part", func(t *rx.Track) string { return percent(fromX(t)) })),
			h.Div(veilStyle.Sheet(), h.Data("end", "true"), css.BindProp("--part", func(t *rx.Track) string { return percent(1 - toX(t)) })),
			edge(fromX, fromY), edge(toX, toY))
	})
}

var layerStill = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("position: absolute; inset: 0; pointer-events: none"))
}}
