// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// Going to another page builds it in memory and reads its records, all in one go. The browser paints
// nothing meanwhile. So the app first paints one picture that answers the press: the mark of the menu
// goes to the new page, and a turning ring waits to be needed. Only then the
// work begins. The ring and the fade are opacity and transform, which the browser moves by itself while
// the program is busy. The new page comes with all it has read, and fades in.

const (
	// pressCounts is how long after a press a change of the page still comes from it. Back and Forward come
	// without a press on the page, and must not be held up: the router would put the address back.
	pressCounts = 500 * time.Millisecond
	// noFrame is when the work begins although the browser paints nothing, as in a window that is hidden.
	noFrame = 400 * time.Millisecond
)

// turning is a page that somebody asked for and that is not there yet.
type turning struct {
	// to is the path of that page, or nothing.
	to *rx.Signal[string]
	// pressed is there for a moment after somebody pressed a button of the mouse, a finger or Enter. It
	// stops the timer that takes it away.
	pressed guarded[func()]
	// next is the newest page asked for. An earlier one is forgotten.
	next guarded[*nextPage]
	// passes is the turn whose work has begun, so that nothing holds it up again.
	passes guarded[*nextPage]
	watch  sync.Once
}

type nextPage struct {
	address string
}

// presses notes when somebody presses something, anywhere on the page or in a drawer over it.
func (m *motions) presses() h.Item {
	press := func() {
		m.turning.unpress()
		m.turning.pressed.set(rx.After(m.app, pressCounts, func() { m.turning.pressed.set(nil) }))
	}
	return h.Group(
		h.OnDocument("pointerup", func(e h.Event) {
			if e.Button() == 0 {
				press()
			}
		}),
		h.OnDocument("keydown", func(e h.Event) {
			if e.Key() == "Enter" || e.Key() == " " {
				press()
			}
		}),
	)
}

// unpress forgets the last press, and reports whether there was one just now.
func (t *turning) unpress() bool {
	stop := t.pressed.swap(nil)
	if stop != nil {
		stop()
	}
	return stop != nil
}

// watchTurns makes the router ask here before it leaves a page. It is asked before any page is, so that a
// page with unsaved work asks its question once.
func (m *motions) watchTurns(ctx context.Context) {
	owner, ok := rx.OwnerFromContext(m.app)
	if !ok {
		return
	}
	m.turning.watch.Do(func() {
		rc := router.From(ctx)
		router.OnBeforeLeave(rx.WithOwner(ctx, owner), func(to router.Location) bool { return !m.holds(rc, to) })
	})
}

// holds reports whether the way to another page has to wait for the picture that answers the press.
func (m *motions) holds(rc *router.Context, to router.Location) bool {
	here := rc.Location(rx.Untracked())
	if to.Path == here.Path || m.turning.passes.get() != nil {
		return false
	}
	if !m.turning.unpress() {
		return false
	}
	t := &nextPage{address: addressText(to)}
	m.turning.next.set(t)
	m.turning.to.Set(to.Path)
	m.afterPicture(func() { m.begin(rc, t) })
	return true
}

// begin goes to the page. When a page with unsaved work says no, everything is as it was.
func (m *motions) begin(rc *router.Context, t *nextPage) {
	if m.turning.next.get() != t {
		return
	}
	m.turning.passes.set(t)
	defer func() {
		m.turning.passes.set(nil)
		m.turning.to.Set("")
	}()
	rc.Navigate(t.address)
}

// afterPicture runs do once, when the browser has painted what is on the page now.
func (m *motions) afterPicture(do func()) {
	// Whoever comes second must not wait for the first, as a sync.Once would let it: the work can take
	// long, and a timer that waits stops the page in a development build.
	var done guarded[bool]
	now := func() {
		if !done.swap(true) {
			do()
		}
	}
	late, painted := rx.After(m.app, noFrame, now), false
	m.frames.Subscribe(func(float64) bool {
		// A frame is painted after what is asked for it has run, so only the second one tells that the
		// first is there. A timer would not do: a due one runs in the same turn, before the painting.
		if !painted {
			painted = true
			return true
		}
		late()
		now()
		return false
	})
}

// AtOnce lets do change the page without waiting for a picture, for a change that says more to the router
// than an address. The router does not tell what else it was told.
func (r *Runtime) AtOnce(do func()) {
	r.motions.turning.unpress()
	do()
}

func addressText(to router.Location) string {
	out := to.Path
	if to.RawQuery != "" {
		out += "?" + to.RawQuery
	}
	if to.Hash != "" {
		out += "#" + to.Hash
	}
	return out
}

// Whereto is the path of the page that somebody is on or has just asked for, for a menu that answers a
// press at once.
func Whereto(ctx context.Context) rx.Getter[string] {
	rc := router.From(ctx)
	m, ok := rx.Use(ctx, motionsKey)
	return func(t *rx.Track) string {
		if ok {
			if to := m.turning.to.Get(t); to != "" {
				return to
			}
		}
		return rc.Path(t)
	}
}

var (
	awayStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: fixed; inset-block-start: calc(" + barHeight + " + var(--fw-space-xl)); inset-inline: var(--turn-side, 0px) 0; z-index: var(--fw-z-sticky); display: grid; justify-items: center; pointer-events: none; will-change: opacity; animation: var(--fw-anim-fade); animation-delay: var(--turn-wait)"))
	}}
	awayRingStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; padding: var(--fw-space-sm); border: var(--fw-line-subtle); border-radius: var(--fw-radius-full); background: var(--fw-surface-elev); box-shadow: var(--fw-shadow-md)"))
	}}
)

// OnTheWay is an item of the element around every page: it shows a turning ring while the next one is on its
// way. A page that is there within a moment never shows it.
func OnTheWay(ctx context.Context) h.Item {
	m, ok := rx.Use(ctx, motionsKey)
	if !ok {
		return h.Group()
	}
	away := func(t *rx.Track) bool { return m.turning.to.Get(t) != "" }
	return h.Group(
		m.presses(),
		h.BindAttr("data-moves", func(t *rx.Track) string { return strconv.FormatBool(!m.still(t)) }),
		h.If(away, func(ctx context.Context) h.Node {
			return h.Div(awayStyle.Sheet(), h.Data("turn", ""), h.Div(awayRingStyle.Sheet(),
				widgets.Spinner(ctx, widgets.SpinnerOpts{Common: kit.Common{ID: "turning", Size: kit.SizeLg}, Still: m.still(rx.Untracked())})))
		}),
	)
}

// turnRules are the fades of the page itself, each part for itself. The title of a page stands in the bar of
// the app: a fade of the whole page would put it behind the bar, and moving the page would take it along.
func turnRules() []css.GlobalRule {
	const parts = ":is([data-page] > :not(header), [data-page] > header > *)"
	return []css.GlobalRule{
		css.Global(css.LayerBase, ":root", css.Decls("--turn-wait: var(--fw-duration-fast)")),
		// The ring stands over the middle of the page, which begins beside the menu.
		css.Global(css.LayerWhen, `:root:has([data-column="true"])`, css.Decls("--turn-side: var(--fw-size-nav-rail)")),
		css.Global(css.LayerWhen, `:root:has([data-column="true"][data-slim="true"])`, css.Decls("--turn-side: var(--fw-size-nav-rail-slim)")),
		css.Global(css.LayerWhen, `[data-moves="true"] `+parts, css.Decls("animation: var(--fw-anim-fade)")),
	}
}
