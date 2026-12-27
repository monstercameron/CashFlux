// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"math"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/anim"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// SwipeSide is what a swipe to one side does.
type SwipeSide struct {
	// Word stands on the side that comes free while the finger moves.
	Word kit.Text
	Do   func()
	// Off says that this side does nothing now. The content then does not move that way.
	Off rx.Getter[bool]
}

// SwipeOpts describe content that is decided with one swipe.
type SwipeOpts struct {
	// Left and Right are optional. Every side needs a button and a key as well, because a swipe is
	// neither seen nor possible for everybody.
	Left, Right *SwipeSide
	// Busy holds the content still while a decision is on its way, and where the finger left it.
	Busy rx.Getter[bool]
	// Hint says once, on screens that are touched, what the swipes do.
	Hint kit.Text
	Body func(context.Context) h.Node
}

// swipeFar is how far a finger has to go, in pixels, before letting go decides.
const swipeFar = 96

// swipeAbove is how far above the finger the word stands, in pixels.
const swipeAbove = 88

// swipe is a finger on the content.
type swipe struct {
	o     SwipeOpts
	still rx.Getter[bool]
	// moved is how far the finger went, to the right above zero.
	moved *rx.Signal[float64]
	held  *rx.Signal[bool]
	// gone says that letting go decided. The content stays there until that is done.
	gone *rx.Signal[bool]
	// top is where the word stands: above the finger, because the content can be longer than the screen.
	top     *rx.Signal[float64]
	frame   *h.ElRef
	pointer int
	x, y    float64
}

// Swipe lets a finger decide: the content follows it and shows what letting go will do. Going back
// before letting go decides nothing. A mouse selects text as usual.
func Swipe(ctx context.Context, o SwipeOpts) h.Node {
	s := &swipe{o: o, still: anim.MotionPreference(ctx), moved: rx.New(0.0), held: rx.New(false), gone: rx.New(false), top: rx.New(0.0), frame: &h.ElRef{}}
	touched := observers.MatchMedia(ctx, ds.Coarse)
	return h.Div(swipeStyle.Sheet(), h.Data("swipe", ""), h.Ref(s.frame),
		h.BindAttr("data-away", func(t *rx.Track) string { return boolText(s.shift(t) != 0) }),
		s.word(ctx, o.Right, 1), s.word(ctx, o.Left, -1),
		h.Div(swipeContent.Sheet(), h.BindAttr("data-held", func(t *rx.Track) string { return boolText(s.held.Get(t)) }),
			css.BindProp("--shift", func(t *rx.Track) string {
				if s.still(t) {
					return "0px"
				}
				return strconv.FormatFloat(s.shift(t), 'f', 0, 64) + "px"
			}),
			h.OnPointerDown(s.down), h.OnPointerMove(s.move), h.OnPointerUp(s.up),
			h.OnPointerCancel(func(h.Event) { s.held.Set(false) }),
			o.Body(ctx)),
		h.If(func(t *rx.Track) bool { return !o.Hint.Zero() && touched(t) }, func(ctx context.Context) h.Node {
			return h.P(swipeHint.Sheet(), o.Hint.Node(ctx))
		}))
}

func (s *swipe) busy(t *rx.Track) bool { return s.o.Busy != nil && s.o.Busy(t) }

// side is what a move of this length does, or nil.
func (s *swipe) side(t *rx.Track, moved float64) *SwipeSide {
	side := s.o.Right
	if moved < 0 {
		side = s.o.Left
	}
	if moved == 0 || side == nil || side.Off != nil && side.Off(t) {
		return nil
	}
	return side
}

// shift is where the content is.
func (s *swipe) shift(t *rx.Track) float64 {
	moved := s.moved.Get(t)
	if s.held.Get(t) && s.side(t, moved) != nil || s.gone.Get(t) && s.busy(t) {
		return moved
	}
	return 0
}

func (s *swipe) down(e h.Event) {
	if e.PointerType() != "touch" || !e.IsPrimaryButton() || s.held.Peek() || s.busy(rx.Untracked()) {
		return
	}
	s.pointer, s.x, s.y = e.PointerID(), e.ClientX(), e.ClientY()
	s.top.Set(max(s.y-s.frame.BoundingRect().Top-swipeAbove, 0))
	s.moved.Set(0)
	s.gone.Set(false)
	s.held.Set(true)
}

func (s *swipe) move(e h.Event) {
	if !s.held.Peek() || e.PointerID() != s.pointer {
		return
	}
	x, y := e.ClientX()-s.x, e.ClientY()-s.y
	if math.Abs(x) < 2*math.Abs(y) {
		x = 0 // rather up or down
	}
	s.moved.Set(x)
}

func (s *swipe) up(e h.Event) {
	if !s.held.Peek() || e.PointerID() != s.pointer {
		return
	}
	s.move(e)
	moved := s.moved.Peek()
	side := s.side(rx.Untracked(), moved)
	s.held.Set(false)
	if side != nil && math.Abs(moved) >= swipeFar && !s.busy(rx.Untracked()) {
		s.gone.Set(true)
		side.Do()
	}
}

// word is what letting go on this side does. The buttons say the same to a screen reader.
func (s *swipe) word(ctx context.Context, side *SwipeSide, toward float64) h.Node {
	if side == nil {
		return h.Fragment()
	}
	at := func(t *rx.Track) float64 { return min(max(s.shift(t)*toward/swipeFar, 0), 1) }
	return h.Div(swipeWord.Sheet(), h.Aria("hidden", "true"),
		h.Data("side", map[bool]string{true: "right", false: "left"}[toward > 0]),
		h.BindAttr("data-ready", func(t *rx.Track) string { return boolText(at(t) == 1) }),
		css.BindProp("--top", func(t *rx.Track) string { return strconv.FormatFloat(s.top.Get(t), 'f', 0, 64) + "px" }),
		css.BindProp("--near", func(t *rx.Track) string { return strconv.FormatFloat(at(t), 'f', 2, 64) }),
		side.Word.Node(ctx))
}

var (
	swipeStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; min-width: 0"),
			// What slides out must not make the page wider.
			css.AttrSel(`[data-away="true"]`, css.Decls("overflow-x: clip; overflow-clip-margin: var(--fw-space-md)")))
	}}
	swipeContent = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; translate: var(--shift) 0; touch-action: pan-y pinch-zoom; transition: translate var(--fw-duration-fast) var(--fw-ease-out)"),
			css.AttrSel(`[data-held="true"]`, css.Decls("transition: none")),
			css.ReducedMotion(css.Decls("transition: none")))
	}}
	// The word lies above the content, so that it can be read without motion too.
	// A long word with large text keeps its frame around it and does not make the page wider.
	swipeWord = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; z-index: 1; inset-block-start: var(--top); max-width: 45%; min-width: min-content; padding: var(--fw-space-2xs) var(--fw-space-sm); border: var(--fw-border-width-strong) solid var(--fw-muted); border-radius: var(--fw-radius-sm); background: var(--fw-surface-elev); font-weight: var(--fw-weight-bold); color: var(--fw-fg-soft); opacity: var(--near); pointer-events: none"),
			css.AttrSel(`[data-side="right"]`, css.Decls("left: var(--fw-space-md)")),
			css.AttrSel(`[data-side="left"]`, css.Decls("right: var(--fw-space-md)")),
			css.AttrSel(`[data-ready="true"]`, css.Decls("border-color: var(--fw-emerald); color: var(--fw-emerald)")))
	}}
	swipeHint = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: var(--fw-space-xs) 0 0; font-size: var(--fw-text-sm); color: var(--fw-muted); text-align: center"))
	}}
)
