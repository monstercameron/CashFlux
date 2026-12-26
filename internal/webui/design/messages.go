// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// Toaster shows what the app says after a command, such as "Saved" with Undo. Its messages can be reached
// with Tab after the last button of an open drawer or question, and their time does not run out while the
// focus or the pointer is on them.
type Toaster struct {
	*widgets.Toaster
	app    context.Context
	region *h.ElRef
	// height is how high the messages are, in pixels.
	height *rx.Signal[float64]
	// flow puts the messages below the page when they would cover more than half the room between the
	// header and the bottom edge of the window.
	flow *rx.Signal[bool]

	mu     sync.Mutex
	showMu sync.Mutex // serialises Show and Dismiss without holding mu across widget callbacks
	clocks map[string]*messageClock
	// up is the id in the document of each message that has a name, while it is up.
	up    map[string]string
	shown int
	// focused and pointed say why the time stands still.
	focused, pointed bool
	// pointerDown tracks whether a pointer press is active so that focusin caused by a mouse click
	// does not bypass the resting-pointer accidental-action guard.
	pointerDown  bool
	focusedByKey bool
	// pointerKnown, pointerX and pointerY track the last non-touch pointer position. waitingMove stays
	// true after Show until the pointer moves to a new place, so a message appearing under a resting
	// pointer does not pause until the pointer moves away.
	pointerKnown bool
	pointerX     float64
	pointerY     float64
	waitingMove  bool
	// left is where the focus was before it went to a message.
	left *h.ElRef
}

// messageClock is the time a message stays.
type messageClock struct {
	stays time.Duration
	stop  func()
}

func newToaster(ctx context.Context) *Toaster {
	m := &Toaster{
		app: ctx, region: &h.ElRef{}, height: rx.New(0.0), flow: rx.New(false),
		clocks: map[string]*messageClock{}, up: map[string]string{},
	}
	m.Toaster = widgets.NewToaster(ctx, widgets.ToasterOpts{OnDismiss: m.gone, Common: kit.Common{Attrs: []h.Item{
		h.OnMount(m.measure), h.Ref(m.region),
		h.BindAttr("data-flow", said(m.flow.Get)),
		h.OnDocument("keydown", m.tab, h.Capture()),
		h.OnDocument("focusin", m.noteFocus, h.Capture()),
		h.OnDocument("pointermove", m.notePointer, h.Capture()),
		h.OnDocument("pointerdown", m.notePointerDown, h.Capture()),
		h.OnDocument("pointerup", m.notePointerUp, h.Capture()),
		h.OnDocument("pointercancel", m.notePointerUp, h.Capture()),
		h.OnFocusIn(m.focusEntered), h.OnFocusOut(m.focusLeft),
		h.OnPointerEnter(m.pointerOver), h.OnPointerMove(m.pointerOver), h.OnPointerLeave(func(h.Event) { m.hold(&m.pointed, false) }),
	}}})
	return m
}

// restingClickGuard ignores a click on a toast action right after it appears under a resting pointer,
// preventing a double-click on Save from accidentally triggering Undo.
const restingClickGuard = 500 * time.Millisecond

// Show raises a message and returns its id in the document. A message takes the place of the one with the
// same ID that is up. Show keeps the time itself, because the widget cannot stop it:
// monstercameron/GoWebFrameWidgets#288.
func (m *Toaster) Show(toast widgets.Toast) string {
	m.showMu.Lock()
	defer m.showMu.Unlock()
	if toast.ID != "" {
		toast.ID = m.place(toast.ID)
	}
	var guarding atomic.Bool
	guarding.Store(true)
	rx.After(m.app, restingClickGuard, func() { guarding.Store(false) })
	var shownID string
	if act := toast.OnAction; !toast.KeepOnAction {
		toast.KeepOnAction = true
		toast.OnAction = func() {
			if m.ignoreAccidentalAction(guarding.Load()) {
				return
			}
			m.mu.Lock()
			target := shownID
			m.mu.Unlock()
			if target != "" {
				m.Dismiss(target)
			}
			if act != nil {
				act()
			}
			rx.AfterCommit(m.app, m.leaveToast)
		}
	}
	stays := toast.Duration
	if stays == 0 {
		stays = ds.Duration("--fw-delay-toast")
	}
	toast.Duration = -1
	// Reset flow before mounting so a replacement toast never inherits a previous tall toast's position.
	m.flow.Set(false)
	id := m.Toaster.Show(toast)
	// A message that was taken away with the focus on it says nothing about that.
	focused := holdsFocus(m.region)
	m.mu.Lock()
	defer m.mu.Unlock()
	shownID = id
	m.focused = focused
	m.focusedByKey = focused && !m.pointerDown
	if old := m.clocks[id]; old != nil {
		old.halt()
	}
	delete(m.clocks, id)
	// A pointer already resting where the message appears did not move to it.
	m.waitingMove = true
	if m.pointed {
		m.pointed = false
		for other := range m.clocks {
			m.start(other)
		}
	}
	if stays > 0 {
		m.clocks[id] = &messageClock{stays: stays}
		m.start(id)
	}
	return id
}

func (m *Toaster) ignoreAccidentalAction(guarding bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return guarding && m.waitingMove && !m.focusedByKey
}

func (m *Toaster) notePointerDown(e h.Event) {
	m.mu.Lock()
	m.pointerDown = true
	m.mu.Unlock()
	m.notePoint(e.PointerType(), e.ClientX(), e.ClientY())
}

func (m *Toaster) notePointerUp(h.Event) {
	m.mu.Lock()
	m.pointerDown = false
	m.mu.Unlock()
}

func (m *Toaster) focusEntered(h.Event) {
	m.mu.Lock()
	m.focusedByKey = !m.pointerDown
	m.mu.Unlock()
	m.hold(&m.focused, true)
}

func (m *Toaster) focusLeft(h.Event) {
	m.mu.Lock()
	m.focusedByKey = false
	m.mu.Unlock()
	m.hold(&m.focused, false)
}

// Dismiss takes a message away by the id that Show returned, or by the name it was given.
func (m *Toaster) Dismiss(id string) {
	m.showMu.Lock()
	defer m.showMu.Unlock()
	m.mu.Lock()
	if up := m.up[id]; up != "" {
		id = up
	}
	m.mu.Unlock()
	m.gone(id)
	m.Toaster.Dismiss(id)
}

// place is the id in the document for a message with this name: that of the one it replaces, or a new one.
// One that is leaving still has its id until it is out of sight, and the widget would draw the next one
// with that id beside it: monstercameron/GoWebFrameWidgets#297.
func (m *Toaster) place(name string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.up[name] == "" {
		m.shown++
		m.up[name] = name + "-" + strconv.Itoa(m.shown)
	}
	return m.up[name]
}

// gone forgets a message that leaves.
func (m *Toaster) gone(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	maps.DeleteFunc(m.up, func(_, up string) bool { return up == id })
	if clock := m.clocks[id]; clock != nil {
		clock.halt()
		delete(m.clocks, id)
	}
}

// start lets the time of a message run, from its beginning. The lock is held.
func (m *Toaster) start(id string) {
	clock := m.clocks[id]
	if clock.halt(); m.focused || m.pointed {
		return
	}
	clock.stop = rx.After(m.app, clock.stays, func() {
		m.mu.Lock()
		current := m.clocks[id] == clock
		if current {
			delete(m.clocks, id)
		}
		m.mu.Unlock()
		if current {
			m.Dismiss(id)
		}
	})
}

func (c *messageClock) halt() {
	if c.stop != nil {
		c.stop()
		c.stop = nil
	}
}

// hold stops the time of all messages, and starts it again when nothing is on them any more.
func (m *Toaster) hold(why *bool, on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if *why == on {
		return
	}
	*why = on
	for id := range m.clocks {
		m.start(id)
	}
}

// notePointer tracks non-touch pointer movement so that only a move to a new position holds a message.
func (m *Toaster) notePointer(e h.Event) { m.notePoint(e.PointerType(), e.ClientX(), e.ClientY()) }

func (m *Toaster) notePoint(pointerType string, x, y float64) {
	if pointerType == "touch" {
		return
	}
	m.mu.Lock()
	moved := m.pointerKnown && (x != m.pointerX || y != m.pointerY)
	m.pointerX, m.pointerY, m.pointerKnown = x, y, true
	if moved {
		m.waitingMove = false
	}
	m.mu.Unlock()
}

// pointerOver pauses the messages only after the pointer has moved since the last message appeared.
func (m *Toaster) pointerOver(e h.Event) { m.pointerHold(e.PointerType()) }

func (m *Toaster) pointerHold(pointerType string) {
	if pointerType == "touch" {
		return
	}
	m.mu.Lock()
	waiting := m.waitingMove
	m.mu.Unlock()
	if waiting {
		return
	}
	m.hold(&m.pointed, true)
}

// measure keeps the height of the messages. The region is empty, and so 0 high, while there are none.
// When the one with the focus goes, the focus goes back to where it came from.
func (m *Toaster) measure(ctx context.Context, el *h.ElRef) {
	size, view := observers.ElementSize(ctx, el), observers.ViewportSize(ctx)
	bar := Use(ctx).bar
	rx.WatchSync(ctx, func(t *rx.Track) {
		height := size(t).Height
		m.height.Set(height)
		bottom := 0.0
		if b := el.Closest("body").Find("[data-bottom-bar]"); b.IsConnected() {
			bottom = b.BoundingRect().Height
		}
		m.flow.Set(flowsBelow(m.flow.Peek(), height, view(t).Height, bar.Get(t), bottom))
		if height == 0 {
			m.hold(&m.pointed, false)
		}
		if !holdsFocus(el) {
			m.hold(&m.focused, false)
		}
		m.restoreFocus()
	})
}

// noteFocus remembers the last focused control outside the toast region so Undo can return focus there.
func (m *Toaster) noteFocus(h.Event) {
	if m.region == nil {
		return
	}
	body := m.region.Closest("body")
	if !body.IsConnected() {
		return
	}
	el := body.Find(":focus")
	if !el.IsConnected() || el.Closest("[data-toast-width]").IsConnected() || focusLost(body) {
		return
	}
	m.left = el
}

// leaveToast moves focus out of a toast whose action just dismissed it, even while its exit transition
// keeps the button momentarily mounted.
func (m *Toaster) leaveToast() {
	if m.region == nil {
		return
	}
	body := m.region.Closest("body")
	if !body.IsConnected() || (!focusLost(body) && !holdsFocus(m.region)) {
		return
	}
	if target := m.focusTarget(body); target != nil {
		m.left = nil
		target.Focus()
	}
}

// restoreFocus returns focus after a toast closes, preventing focus from dropping to body.
func (m *Toaster) restoreFocus() {
	if m.region == nil {
		return
	}
	body := m.region.Closest("body")
	if !body.IsConnected() || !focusLost(body) {
		return
	}
	if target := m.focusTarget(body); target != nil {
		m.left = nil
		target.Focus()
	}
}

func (m *Toaster) focusTarget(body *h.ElRef) *h.ElRef {
	if m.left != nil && m.left.IsConnected() {
		return m.left
	}
	if top := topSurface(m.region); top != nil {
		return top
	}
	if h1 := body.Find("[data-page] h1"); h1.IsConnected() {
		return h1
	}
	if main := body.Find("main"); main.IsConnected() {
		return main
	}
	return nil
}

// flowsBelow reports whether floating messages would cover more than half the room between the header
// and the bottom edge of the window. Once placed below the page, they stay there until they close so
// that a wider line shrinking in height cannot oscillate back and forth.
func flowsBelow(was bool, message, window, bar, bottom float64) bool {
	if message <= 0 || window <= 0 {
		return false
	}
	if was {
		return true
	}
	usable := window - bar - bottom
	if usable <= 0 {
		return true
	}
	return message*2 > usable
}

// openSurface is a drawer, a question, the picture viewer or a command list that is open.
const openSurface = `[aria-modal="true"]:is([role="dialog"], [role="alertdialog"])`

// tab takes the buttons of the messages in as the last stops of what is open. The focus trap of a dialog
// knows only what is inside it, and nothing can be added to it: monstercameron/GoWebFrameWerks#245.
// It hears the key before the trap does.
func (m *Toaster) tab(e h.Event) {
	m.mu.Lock()
	m.pointerDown = false
	m.mu.Unlock()
	if e.Key() != "Tab" || e.CtrlKey() || e.MetaKey() || e.AltKey() {
		return
	}
	said, open := stops(m.region), topSurface(m.region)
	if len(said) == 0 || open == nil {
		return
	}
	theirs, step := stops(open), 1
	if e.ShiftKey() {
		step = -1
	}
	all := slices.Concat(theirs, said)
	at := slices.IndexFunc(all, hasFocus)
	if hasFocus(open) { // the surface itself, as after it opened without a field
		switch {
		case step < 0:
			at = 0
		case len(theirs) == 0:
			at = len(all) - 1
		default:
			at = -1
		}
	}
	to := (at + step + len(all)) % len(all)
	if at < 0 || at < len(theirs) && to < len(theirs) {
		return // the browser goes there by itself
	}
	switch {
	case to < len(theirs):
		m.left = nil
	case at < len(theirs):
		m.left = all[at]
	}
	e.PreventDefault()
	e.StopPropagation()
	all[to].Focus()
}

// topSurface is what is open on top, or nil. What lies below it is inert.
func topSurface(from *h.ElRef) *h.ElRef {
	open := from.Closest("body").FindAll(openSurface)
	for _, el := range slices.Backward(open) {
		if !el.Closest("[inert]").IsConnected() {
			return el
		}
	}
	return nil
}

// stops are what Tab reaches inside an element, in order. Of radio buttons that is the chosen one.
func stops(in *h.ElRef) []*h.ElRef {
	const reached = `:is(a[href], button, input:not([type="hidden"], [type="radio"]), input[type="radio"]:checked, select, textarea, summary, [tabindex]):not(:disabled, [tabindex="-1"], [inert] *)`
	return slices.DeleteFunc(in.FindAll(reached), func(el *h.ElRef) bool {
		r := el.BoundingRect()
		return r.Width <= 0 || r.Height <= 0
	})
}

// Messages draws the messages. The shell puts it on the page once. A message covers no button of an open
// drawer, question or dock: those keep as much room free at their lower end as the message takes, however
// large the text is.
func Messages(ctx context.Context) h.Node {
	r := Use(ctx)
	return h.Fragment(
		h.Style(h.Text(func(t *rx.Track) string {
			return chromeVars(r.Toasts.height.Get(t), r.dock.Get(t), r.bar.Get(t), r.barEnd.Get(t))
		})),
		r.Toasts.Node(ctx))
}

// messageRoom tells the document how high the messages, the inside of the dock and the header are. The messages lie in
// another branch of the document than what makes room for them, so only its root can hold these numbers.
func messageRoom(message, dock, bar float64) string {
	return chromeVars(message, dock, bar, 0)
}

func chromeVars(message, dock, bar, barEnd float64) string {
	var rules []css.GlobalRule
	say := func(name string, height float64, around string) {
		if height > 0 {
			px := strconv.FormatFloat(height, 'f', 1, 64) + "px"
			rules = append(rules, css.Global(css.LayerBase, ":root", css.Decls(name+": calc("+px+" + "+around+")")))
		}
	}
	say("--message-room", message, "max(var(--fw-space-md), var(--cf-safe-bottom, env(safe-area-inset-bottom))) + var(--fw-space-sm)")
	say("--dock-room", dock, "2 * var(--fw-space-sm) + var(--fw-space-xs)")
	say("--bar-height", bar, "var(--fw-border-width)")
	if barEnd > 0 {
		px := strconv.FormatFloat(barEnd, 'f', 1, 64) + "px"
		rules = append(rules, css.Global(css.LayerBase, ":root", css.Decls("--bar-end: "+px)))
	}
	return css.RenderGlobalCSS(rules)
}

// messageRules make the room. An open drawer or question covers the bottom bar and the dock, so the
// messages go down to the edge of the window then. When messages would cover more than half the room
// between the header and the bottom edge of a page without a dock or dialog, they sit below the page.
func messageRules() []css.GlobalRule {
	const (
		drawer = openSurface + `[data-width][data-side]:not([data-side="top"])`
		viewer = openSurface + `:has(> [data-arrows])`
		middle = `[data-top]:has(> ` + openSurface + `)`
		pinned = `[data-dock][data-pinned="true"]`
		modal  = drawer + `, [data-top] > ` + openSurface + `, ` + openSurface + ` > [data-arrows]`
		open   = `:root:has(` + modal + `) [data-toast-width]`
		flow   = `[data-toast-width][data-flow="true"]`
		page   = `:root:not(:has(` + modal + `, ` + flow + `)) [data-page]:not(:has(` + pinned + `))`
		moving = "(prefers-reduced-motion: no-preference)"
		how    = " var(--fw-duration-moderate) var(--fw-ease-out)"
	)
	room := func(least string) css.Rule {
		return css.Decls("padding-block-end: max(" + least + ", var(--message-room, 0px))")
	}
	return []css.GlobalRule{
		css.Global(css.LayerWhen, drawer, room("var(--fw-pad-inset-lg)")),
		css.Global(css.LayerWhen, viewer, room("max(var(--fw-space-sm), env(safe-area-inset-bottom))")),
		css.Global(css.LayerWhen, middle, room("var(--fw-space-md)")),
		// When a dialog's height is squeezed by a tall message or an open on-screen keyboard, let the
		// dialog itself scroll instead of collapsing its body or letting its buttons overflow onto the message.
		css.Global(css.LayerWhen, middle+" > "+openSurface, css.Decls("overflow-y: auto; overscroll-behavior: contain")),
		css.GlobalMedia(css.LayerWhen, ds.BelowMD, middle+" > "+openSurface, css.Decls("padding: min(var(--fw-pad-inset-lg), 5vw)")),
		css.GlobalMedia(css.LayerWhen, ds.BelowMD, ":root:has([data-toast-width] [data-tone]) "+middle+" > "+openSurface+" > div:nth-child(2)", css.Decls("flex: 1 0 auto; overflow-y: visible")),
		css.GlobalMedia(css.LayerWhen, ds.Short, middle+" > "+openSurface+" > div:nth-child(2)", css.Decls("flex: 1 0 auto; overflow-y: visible")),
		css.Global(css.LayerWhen, page, room("var(--fw-space-lg)")),
		// With a pinned dock the message sits above it, so the room belongs before the dock rather than after it.
		css.Global(css.LayerWhen, pinned, css.Decls("margin-block-start: var(--message-room, 0px)")),
		// Keep what takes the focus or is scrolled into view clear of a message.
		css.Global(css.LayerWhen, ":is("+drawer+", "+viewer+", "+middle+")", css.Decls("scroll-padding-bottom: var(--message-room, 0px)")),
		css.Global(css.LayerWhen, `:root:not(:has(`+pinned+`, `+flow+`))`, css.Decls("scroll-padding-bottom: calc(var(--w-bottom-bar-space, 0rem) + max(var(--fw-space-sm), var(--message-room, 0px)))")),
		css.Global(css.LayerWhen, `[data-page]:has(`+pinned+`) :is(a, button, input, select, textarea, summary, [tabindex]):not([data-dock] *)`, css.Decls("scroll-margin-bottom: calc(var(--dock, 0px) + 3 * var(--fw-space-sm) + var(--fw-space-xs) + var(--message-room, 0px))")),
		css.Global(css.LayerWhen, `:root [data-page] > `+pinned+` :is(a, button)`, css.Decls("scroll-margin-bottom: 0")),
		css.Global(css.LayerWhen, `:root:not(:has(`+modal+`, `+pinned+`)) `+flow, css.Decls("position: relative; inset: auto; width: auto; max-width: none; margin-block-start: calc(-1 * var(--w-bottom-bar-space, 0rem)); padding-inline: var(--fw-space-md); padding-block-end: calc(var(--w-bottom-bar-space, 0rem) + var(--fw-space-md)); box-sizing: border-box")),
		css.GlobalMedia(css.LayerWhen, moving, ":is("+drawer+", "+viewer+", "+middle+", "+page+")", css.Decls("transition: padding-block-end"+how)),
		css.GlobalMedia(css.LayerWhen, moving, pinned, css.Decls("transition: margin-block-start"+how)),
		css.Global(css.LayerWhen, open, css.Decls("--fw-inset-toast: 0rem; --w-bottom-bar-space: 0rem")),
		css.GlobalMedia(css.LayerWhen, moving, `[data-toast-width]:not([data-flow="true"])`, css.Decls("transition: bottom"+how)),
		// Cap tall floating toasts so their action button stays reachable inside the viewport.
		css.Global(css.LayerWhen, `[data-toast-width]:not([data-flow="true"]) [data-tone]`, css.Decls("max-block-size: min(40vh, 16rem); overflow-y: auto")),
		// On a phone several messages would leave no room for the question itself. The older ones come back
		// when it is answered, and Activity has the Undo of all of them.
		css.GlobalMedia(css.LayerWhen, ds.BelowMD, open+" > :not(:last-child)", css.Decls("display: none")),
	}
}
