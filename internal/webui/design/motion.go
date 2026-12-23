// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"maps"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/anim"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/graphics"
	"github.com/monstercameron/GoWebFrameWerks/web/storage"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// The clock of the app. Every movement takes its time from here, so that the page writes itself in
// one go: the figure of the answer counts, and before it stands the picture below begins. Everything
// stands after 600 ms.
var (
	countTime  = ds.Duration("--fw-duration-glyph-brisk")
	drawWait   = ds.Duration("--fw-duration-fast")
	drawTime   = ds.Duration("--fw-duration-glyph-brisk")
	changeTime = ds.Duration("--fw-duration-long")
	dropTime   = ds.Duration("--fw-duration-slow")

	easeOut   = ds.Value("--fw-ease-out")
	easeInOut = ds.Value("--fw-ease-in-out")
	easeIn    = ds.Value("--fw-ease-in")
)

// motions is what the app remembers about its movements.
type motions struct {
	// still is true while the person wants no motion.
	still rx.Getter[bool]
	// frames runs what has to be worked out for every picture.
	frames *graphics.FrameScheduler
	// opened is set when a link is pressed, until its page is there. Back and a refresh do not set
	// it. The router does not say how a page was reached: monstercameron/GoWebFrameWerks#227.
	opened guarded[bool]
	// visit is the stay on the page that is shown now. It is kept here and not in the context of the
	// page, because content that is built later gets the context of the place it is put in.
	visit guarded[*visit]
	// saved is the record that was saved last, to be marked in pencil.
	saved *rx.Signal[saving]

	// app lives as long as the app.
	app context.Context

	mu     sync.Mutex
	known  map[string]string     // the figures as they were last seen, by page and name
	places map[string]*keptPlace // where something stood that has just left, by its key
}

var motionsKey = rx.NewKey[*motions]()

// withMotions prepares motion for everything below ctx.
func withMotions(ctx context.Context) context.Context {
	m := &motions{still: anim.MotionPreference(ctx), frames: graphics.NewFrameScheduler(), saved: rx.New(saving{}), app: ctx, known: map[string]string{}, places: map[string]*keptPlace{}}
	rx.OnCleanup(ctx, m.frames.Close)
	const links = "a[href]"
	h.DelegateDocument(ctx, "pointerdown", links, func(h.Event) { m.opened.set(true) })
	h.DelegateDocument(ctx, "pointercancel", links, func(h.Event) { m.opened.set(false) })
	h.DelegateDocument(ctx, "keydown", links, func(e h.Event) { m.opened.set(e.Key() == "Enter") })
	// The first page of a visit writes itself too, unless this is a refresh.
	if started := storage.SessionSignal(ctx, "cashflux.started", false); !started.Peek() {
		m.opened.set(true)
		started.Set(true)
	}
	return rx.Provide(ctx, motionsKey, m)
}

// visit is one stay on a page.
type visit struct {
	*motions
	path string
	// fresh says that somebody came by a link and did not go back or refresh.
	fresh bool

	mu    sync.Mutex
	shown map[string]bool // what has been on the page during this stay
}

// arrive starts a visit. Page calls it before it draws anything.
func arrive(ctx context.Context) {
	if m, ok := rx.Use(ctx, motionsKey); ok {
		path := router.From(ctx).Location(rx.Untracked()).Path
		m.visit.set(&visit{motions: m, path: path, fresh: m.opened.swap(false), shown: map[string]bool{}})
	}
}

// visitOf returns the present visit, or one without motion.
func visitOf(ctx context.Context) *visit {
	if m, ok := rx.Use(ctx, motionsKey); ok {
		if v := m.visit.get(); v != nil {
			return v
		}
	}
	return &visit{motions: &motions{still: rx.Const(true), known: map[string]string{}}, shown: map[string]bool{}}
}

// first reports whether something appears for the first time since the page was opened by a link.
// Only then it is drawn before one's eyes.
func (v *visit) first(name string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	before := v.shown[name]
	v.shown[name] = true
	return v.fresh && !before
}

// since returns the text a figure comes from. moves is false when the figure just stands there: on
// the way back, after a refresh, and when only its cents changed.
func (v *visit) since(name, text string) (before string, moves bool) {
	first := v.first(name)
	v.motions.mu.Lock()
	defer v.motions.mu.Unlock()
	key := v.path + " " + name
	before, seen := v.known[key]
	v.known[key] = text
	if first {
		return "", true
	}
	return before, seen && wholePart(before) != wholePart(text)
}

// wholePart is a figure without its cents.
func wholePart(text string) string {
	if i := strings.LastIndexByte(text, '.'); i >= 0 && len(text)-i <= 3 {
		return text[:i]
	}
	return text
}

// movement is one element going from one place to another. It moves places, sizes as a transform,
// turns and opacity, and nothing that makes the browser lay out the page again.
type movement struct {
	frames     []graphics.Keyframe
	wait, time time.Duration
	ease       string
}

// mover moves one element. A new movement takes the place of one that is under way.
type mover struct {
	ctx     context.Context
	el      *h.ElRef
	running guarded[*graphics.AnimationHandle]
}

func newMover(ctx context.Context, el *h.ElRef) *mover {
	m := &mover{ctx: ctx, el: el}
	rx.OnCleanup(ctx, m.stop)
	return m
}

func (m *mover) stop() { m.running.swap(nil).Cancel() }

// play starts a movement; then, when it is not nil, runs at its end.
func (m *mover) play(mv movement, then func()) {
	handle := graphics.Animate(m.el, mv.held(), graphics.AnimOptions{Duration: mv.wait + mv.time, Fill: "backwards"})
	m.running.swap(handle).Cancel()
	if then != nil {
		handle.OnFinish(then)
	}
}

// held returns the frames with the wait as a part of them, because an animation of Werks has no
// delay: monstercameron/GoWebFrameWerks#228. The curve belongs to each frame, so that it does not
// bend the wait.
func (mv movement) held() []graphics.Keyframe {
	all := mv.wait + mv.time
	if all <= 0 || len(mv.frames) == 0 {
		return mv.frames
	}
	hold := float64(mv.wait) / float64(all)
	at := func(frame graphics.Keyframe, offset float64) graphics.Keyframe {
		out := maps.Clone(frame)
		out["offset"], out["easing"] = strconv.FormatFloat(offset, 'f', 4, 64), mv.ease
		return out
	}
	var out []graphics.Keyframe
	if hold > 0 {
		out = append(out, at(mv.frames[0], 0))
	}
	last := max(len(mv.frames)-1, 1)
	for i, frame := range mv.frames {
		out = append(out, at(frame, hold+(1-hold)*float64(i)/float64(last)))
	}
	return out
}

// moves reports whether an element can move at all: the person wants it to, and it is on a screen.
func (m *motions) moves(el *h.ElRef) bool {
	return !m.still(rx.Untracked()) && el.BoundingRect().Width > 0
}

// percent writes a share as CSS wants it.
func percent(share float64) string { return strconv.FormatFloat(share*100, 'f', 3, 64) + "%" }

// px writes a length measured on the screen.
func px(length float64) string { return strconv.FormatFloat(length, 'f', 1, 64) + "px" }
