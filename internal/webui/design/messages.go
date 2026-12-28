// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/stopgap"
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
	// kept is the height that an open drawer or question keeps free, see keepRoom.
	kept *rx.Signal[float64]
	// keptFor is what keeps more than the messages take, or nil.
	keptFor *h.ElRef
	// flow puts the messages below the page when they would cover more than half the room between the
	// header and the bottom edge of the window.
	flow *rx.Signal[bool]

	mu     sync.Mutex
	showMu sync.Mutex // serialises Show and Dismiss without holding mu across widget callbacks
	clocks map[string]*messageClock
	guards map[string]func()
	// up is the id in the document of each message that has a name, while it is up.
	up    map[string]string
	order []string
	shown int
	// says is the wording of the message saysID, which can change while it is up.
	says   func() widgets.Toast
	saysID string
	// focused and pointed say why the time stands still.
	focused, pointed bool
	// pointerDown tracks whether a pointer press is active. keyNav is true after a real keyboard
	// navigation event (cleared on pointerdown/touchstart/focusout). recentPointer stays true for
	// restingClickGuard after pointer/touch events via rx.After so a touch double-tap sequence
	// (pointerdown -> pointerup -> focusin -> click) cannot bypass the accidental-action guard,
	// while screen-reader virtual focus (with no recent pointer/touch) still activates immediately.
	pointerDown   bool
	keyNav        bool
	recentPointer bool
	pointerGen    uint64
	focusedByKey  bool
	// pointerKnown, pointerX and pointerY track the last non-touch pointer position. waitingMove stays
	// true after Show until the pointer moves to a new place, so a message appearing under a resting
	// pointer does not pause until the pointer moves away.
	pointerKnown bool
	pointerX     float64
	pointerY     float64
	waitingMove  bool
	// left is where the focus was before it went to a message.
	left *h.ElRef
	// leftPlace finds that place again when its row was drawn anew in the meantime.
	leftPlace place
	// spot is the last control outside of the messages that had the focus.
	spot spot
}

// messageClock is the time a message stays.
type messageClock struct {
	stays time.Duration
	stop  func()
}

func newToaster(ctx context.Context) *Toaster {
	m := &Toaster{
		app: ctx, region: &h.ElRef{}, height: rx.New(0.0), kept: rx.New(0.0), flow: rx.New(false),
		clocks: map[string]*messageClock{}, guards: map[string]func(){}, up: map[string]string{},
	}
	m.Toaster = widgets.NewToaster(ctx, widgets.ToasterOpts{
		// Wide enough for a name and its sentence, so that a message stays low and covers little of the page.
		Width: widgets.ToastWidthPanel,
		OnDismiss: func(id string) {
			m.gone(id)
			rx.AfterCommit(m.app, m.leaveToast)
		},
		Common: kit.Common{Attrs: []h.Item{
			h.OnMount(m.measure), h.OnMount(m.watchFocus), h.Ref(m.region),
			h.BindAttr("data-flow", said(m.flow.Get)),
			h.OnDocument("keydown", m.tab, h.Capture()),
			h.OnDocument("focusin", m.noteFocus, h.Capture()),
			h.OnDocument("focusin", m.leaveRoom, h.Capture()),
			h.OnDocument("input", m.giveRoomBack, h.Capture()),
			h.OnDocument("scroll", m.giveRoomBack, h.Capture()),
			h.OnDocument("click", m.pressed, h.Capture()),
			h.OnDocument("pointermove", m.notePointer, h.Capture()),
			h.OnDocument("pointerdown", m.notePointerDown, h.Capture()),
			h.OnDocument("touchstart", m.noteTouchStart, h.Capture()),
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
	endGuard := m.startClickGuard(&guarding)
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
	if m.saysID == id {
		m.says, m.saysID = nil, "" // another message took its place
	}
	m.order = append(slices.DeleteFunc(m.order, func(s string) bool { return s == id }), id)
	if m.guards == nil {
		m.guards = map[string]func(){}
	}
	if old := m.guards[id]; old != nil {
		old()
	}
	m.guards[id] = endGuard
	m.focused = focused
	m.focusedByKey = focused && m.allowFocusActivation()
	if !focused {
		m.keyNav = false
	}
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

// startClickGuard keeps guarding true until restingClickGuard has elapsed after the toast paints.
// It uses a disposable child root so per-toast cleanup handlers never accumulate on m.app.
func (m *Toaster) startClickGuard(guarding *atomic.Bool) func() {
	guardCtx, guardOwner := rx.NewRootContext(m.app)
	var closed atomic.Bool
	var once sync.Once
	end := func() {
		closed.Store(true)
		once.Do(guardOwner.Dispose)
	}
	stopgap.AfterFirstPaint(guardCtx, func() {
		if closed.Load() {
			return
		}
		rx.After(guardCtx, restingClickGuard, func() {
			guarding.Store(false)
			end()
		})
	})
	return end
}

func (m *Toaster) ignoreAccidentalAction(guarding bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return guarding && m.waitingMove && !m.focusedByKey
}

// allowFocusActivation reports whether focus entering a toast represents deliberate keyboard or
// assistive-tech focus rather than a mouse/touch press or double-tap. Caller holds m.mu.
func (m *Toaster) allowFocusActivation() bool {
	if m.pointerDown {
		return false
	}
	if m.keyNav {
		return true
	}
	return !m.recentPointer
}

// markRecentPointer records a pointer/touch event and clears it after restingClickGuard.
func (m *Toaster) markRecentPointer(down bool) {
	m.mu.Lock()
	m.pointerDown = down
	if down {
		m.keyNav = false
	}
	m.recentPointer = true
	m.pointerGen++
	gen := m.pointerGen
	m.mu.Unlock()
	if m.app != nil {
		if _, ok := rx.OwnerFromContext(m.app); ok {
			rx.After(m.app, restingClickGuard, func() {
				m.mu.Lock()
				if m.pointerGen == gen {
					m.recentPointer = false
				}
				m.mu.Unlock()
			})
		}
	}
}

func (m *Toaster) notePointerDown(e h.Event) {
	m.markRecentPointer(true)
	m.notePoint(e.PointerType(), e.ClientX(), e.ClientY())
}

func (m *Toaster) noteTouchStart(h.Event) { m.markRecentPointer(true) }

func (m *Toaster) notePointerUp(h.Event) { m.markRecentPointer(false) }

func (m *Toaster) focusEntered(h.Event) {
	m.mu.Lock()
	m.focusedByKey = m.allowFocusActivation()
	m.mu.Unlock()
	m.hold(&m.focused, true)
}

func (m *Toaster) focusLeft(h.Event) {
	m.mu.Lock()
	m.focusedByKey = false
	m.keyNav = false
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
	if m.saysID == id {
		m.says, m.saysID = nil, ""
	}
	m.order = slices.DeleteFunc(m.order, func(s string) bool { return s == id })
	if clock := m.clocks[id]; clock != nil {
		clock.halt()
		delete(m.clocks, id)
	}
	if end := m.guards[id]; end != nil {
		end()
		delete(m.guards, id)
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
		m.keepRoom(height, topSurface(el))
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

// keepRoom gives what is open more room when the messages grow. When they shrink or go it keeps what it
// has: its buttons stand on that room, and would drop from under a finger that is on its way to Save.
func (m *Toaster) keepRoom(height float64, open *h.ElRef) {
	keeps := open != nil && height < m.kept.Peek()
	m.mu.Lock()
	if m.keptFor = nil; keeps {
		m.keptFor = open
	}
	m.mu.Unlock()
	if !keeps {
		m.kept.Set(height)
	}
}

// giveRoomBack takes away the room that no message needs any more, once somebody types or scrolls: nobody is
// about to press a button then. A press or a focus is no such moment, it may be the one on Save.
func (m *Toaster) giveRoomBack(h.Event) {
	m.mu.Lock()
	kept := m.keptFor != nil
	m.keptFor = nil
	m.mu.Unlock()
	if kept {
		m.kept.Set(m.height.Peek())
	}
}

// leaveRoom takes it away as well when what kept it has closed.
func (m *Toaster) leaveRoom(e h.Event) {
	m.mu.Lock()
	gone := m.keptFor != nil && !m.keptFor.IsConnected()
	m.mu.Unlock()
	if gone {
		m.giveRoomBack(e)
	}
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

func isAltZ(e h.Event) bool {
	return isAltZData(e.Key(), e.Code(), e.AltKey(), e.CtrlKey(), e.MetaKey(), e.ShiftKey())
}

func isAltZData(key, code string, alt, ctrl, meta, shift bool) bool {
	return (strings.EqualFold(key, "z") || code == "KeyZ") && alt && !ctrl && !meta && !shift
}

func isToastNavKey(e h.Event) bool {
	return isToastNavKeyData(e.Key(), e.Code(), e.AltKey(), e.CtrlKey(), e.MetaKey(), e.ShiftKey())
}

func isToastNavKeyData(key, code string, alt, ctrl, meta, shift bool) bool {
	if isAltZData(key, code, alt, ctrl, meta, shift) {
		return true
	}
	switch key {
	case "Tab", "F6", "Enter", " ", "ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight":
		return true
	}
	return false
}

// tab takes the buttons of the messages in as the last stops of what is open. The focus trap of a dialog
// knows only what is inside it, and nothing can be added to it: monstercameron/GoWebFrameWerks#245.
// It hears the key before the trap does.
func (m *Toaster) tab(e h.Event) {
	altZ := isAltZ(e)
	f6 := e.Key() == "F6" && !e.CtrlKey() && !e.MetaKey() && !e.AltKey() && !e.ShiftKey()
	nav := isToastNavKey(e)
	m.mu.Lock()
	m.pointerDown = false
	if nav {
		m.keyNav = true
	}
	m.mu.Unlock()
	if m.escapeFocusedToast(e) {
		return
	}
	if altZ || f6 {
		open := topSurface(m.region)
		if open != nil {
			return
		}
		said := stops(m.region)
		if len(said) == 0 {
			return
		}
		m.noteFocus(e)
		m.mu.Lock()
		m.focusedByKey = true
		m.mu.Unlock()
		e.PreventDefault()
		e.StopPropagation()
		pickToastStop(said).Focus()
		return
	}
	if e.Key() != "Tab" || e.CtrlKey() || e.MetaKey() || e.AltKey() {
		return
	}
	open := topSurface(m.region)
	if open == nil {
		return
	}
	said := stops(m.region)
	if len(said) == 0 {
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
		m.setLeft(nil)
	case at < len(theirs):
		m.setLeft(all[at])
	}
	e.PreventDefault()
	e.StopPropagation()
	all[to].Focus()
}

// escapeFocusedToast closes the focused toast on Escape and returns focus to where it came from
// without letting Escape leak to an underlying drawer or page.
func (m *Toaster) escapeFocusedToast(e h.Event) bool {
	if e.Key() != "Escape" || e.CtrlKey() || e.MetaKey() || e.AltKey() || e.ShiftKey() {
		return false
	}
	if m.region == nil || !holdsFocus(m.region) {
		return false
	}
	id := m.focusedToastID()
	if id == "" {
		return false
	}
	e.PreventDefault()
	e.StopPropagation()
	m.Dismiss(id)
	rx.AfterCommit(m.app, m.leaveToast)
	return true
}

func (m *Toaster) focusedToastID() string {
	m.mu.Lock()
	ids := slices.Clone(m.order)
	m.mu.Unlock()
	for _, id := range slices.Backward(ids) {
		if card := m.region.Find("#" + id); card != nil && card.IsConnected() && holdsFocus(card) {
			return id
		}
	}
	if len(ids) > 0 {
		return ids[len(ids)-1]
	}
	return ""
}

// topSurface is what is open on top, or nil. What lies below it is inert.
func topSurface(from *h.ElRef) *h.ElRef {
	open := from.Closest("body").FindAll(`[aria-modal="true"][role="dialog"], [aria-modal="true"][role="alertdialog"]`) // openSurface, in words that tests know too
	for _, el := range slices.Backward(open) {
		if !el.Closest("[inert]").IsConnected() {
			return el
		}
	}
	return nil
}

// stops are what Tab reaches inside an element, in order. Of radio buttons that is the chosen one.
func stops(in *h.ElRef) []*h.ElRef {
	const reached = `:is(a[href], button, input:not([type="hidden"], [type="radio"]), input[type="radio"]:checked, select, textarea, summary, [tabindex]):not(:disabled, [tabindex="-1"], [inert] *, ` + foldedSelector + `, ` + foldedSelector + ` *)`
	return slices.DeleteFunc(in.FindAll(reached), func(el *h.ElRef) bool {
		r := el.BoundingRect()
		return r.Width <= 0 || r.Height <= 0
	})
}
