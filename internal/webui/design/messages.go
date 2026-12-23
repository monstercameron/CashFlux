// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"sync"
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

	mu     sync.Mutex
	clocks map[string]*messageClock
	// up is the id in the document of each message that has a name, while it is up.
	up    map[string]string
	shown int
	// focused and pointed say why the time stands still.
	focused, pointed bool
	// left is where the focus was before it went to a message.
	left *h.ElRef
}

// messageClock is the time a message stays.
type messageClock struct {
	stays time.Duration
	stop  func()
}

func newToaster(ctx context.Context) *Toaster {
	m := &Toaster{app: ctx, region: &h.ElRef{}, height: rx.New(0.0), clocks: map[string]*messageClock{}, up: map[string]string{}}
	m.Toaster = widgets.NewToaster(ctx, widgets.ToasterOpts{OnDismiss: m.gone, Common: kit.Common{Attrs: []h.Item{
		h.OnMount(m.measure), h.Ref(m.region),
		h.OnDocument("keydown", m.tab, h.Capture()),
		h.OnFocusIn(func(h.Event) { m.hold(&m.focused, true) }), h.OnFocusOut(func(h.Event) { m.hold(&m.focused, false) }),
		h.OnPointerEnter(func(h.Event) { m.hold(&m.pointed, true) }), h.OnPointerLeave(func(h.Event) { m.hold(&m.pointed, false) }),
	}}})
	return m
}

// Show raises a message and returns its id in the document. A message takes the place of the one with the
// same ID that is up. Show keeps the time itself, because the widget cannot stop it:
// monstercameron/GoWebFrameWidgets#288.
func (m *Toaster) Show(toast widgets.Toast) string {
	if toast.ID != "" {
		toast.ID = m.place(toast.ID)
		if act := toast.OnAction; !toast.KeepOnAction {
			toast.OnAction = func() {
				m.gone(toast.ID) // the widget takes it away after this
				if act != nil {
					act()
				}
			}
		}
	}
	stays := toast.Duration
	if stays == 0 {
		stays = ds.Duration("--fw-delay-toast")
	}
	toast.Duration = -1
	id := m.Toaster.Show(toast)
	// A message that was taken away with the focus on it says nothing about that.
	focused := m.region.Find(":focus").IsConnected()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.focused = focused
	if old := m.clocks[id]; old != nil {
		old.halt()
	}
	delete(m.clocks, id)
	if stays > 0 {
		m.clocks[id] = &messageClock{stays: stays}
		m.start(id)
	}
	return id
}

// Dismiss takes a message away by the id that Show returned.
func (m *Toaster) Dismiss(id string) {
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

// measure keeps the height of the messages. The region is empty, and so 0 high, while there are none.
// When the one with the focus goes, the focus goes back to where it came from.
func (m *Toaster) measure(ctx context.Context, el *h.ElRef) {
	size := observers.ElementSize(ctx, el)
	rx.WatchSync(ctx, func(t *rx.Track) {
		m.height.Set(size(t).Height)
		if !el.Find(":focus").IsConnected() {
			m.hold(&m.focused, false)
		}
		if m.left != nil && !el.Closest("body").Find(":focus").IsConnected() {
			m.left.Focus()
			m.left = nil
		}
	})
}

// openSurface is a drawer, a question, the picture viewer or a command list that is open.
const openSurface = `[aria-modal="true"]:is([role="dialog"], [role="alertdialog"])`

// tab takes the buttons of the messages in as the last stops of what is open. The focus trap of a dialog
// knows only what is inside it, and nothing can be added to it: monstercameron/GoWebFrameWerks#245.
// It hears the key before the trap does.
func (m *Toaster) tab(e h.Event) {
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
	at := slices.IndexFunc(all, func(el *h.ElRef) bool { return el.Closest(":focus").IsConnected() })
	if open.Closest(":focus").IsConnected() { // the surface itself, as after it opened without a field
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
		h.Style(h.Text(func(t *rx.Track) string { return messageRoom(r.Toasts.height.Get(t), r.dock.Get(t), r.bar.Get(t)) })),
		r.Toasts.Node(ctx))
}

// messageRoom tells the document how high the messages, the inside of the dock and the header are. The messages lie in
// another branch of the document than what makes room for them, so only its root can hold these numbers.
func messageRoom(message, dock, bar float64) string {
	var rules []css.GlobalRule
	say := func(name string, height float64, around string) {
		if height > 0 {
			px := strconv.FormatFloat(height, 'f', 1, 64) + "px"
			rules = append(rules, css.Global(css.LayerBase, ":root", css.Decls(name+": calc("+px+" + "+around+")")))
		}
	}
	say("--message-room", message, "max(var(--fw-space-md), env(safe-area-inset-bottom)) + var(--fw-space-sm)")
	say("--dock-room", dock, "2 * var(--fw-space-sm) + var(--fw-space-xs)")
	say("--bar-height", bar, "var(--fw-border-width)")
	return css.RenderGlobalCSS(rules)
}

// messageRules make the room. An open drawer or question covers the bottom bar and the dock, so the
// messages go down to the edge of the window then.
func messageRules() []css.GlobalRule {
	const (
		drawer = openSurface + `[data-width][data-side]:not([data-side="top"])`
		viewer = openSurface + `:has(> [data-arrows])`
		middle = `[data-top]:has(> ` + openSurface + `)`
		open   = `:root:has(` + drawer + `, [data-top] > ` + openSurface + `, ` + openSurface + ` > [data-arrows]) [data-toast-width]`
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
		css.GlobalMedia(css.LayerWhen, moving, ":is("+drawer+", "+viewer+", "+middle+")", css.Decls("transition: padding-block-end"+how)),
		css.Global(css.LayerWhen, open, css.Decls("--fw-inset-toast: 0rem; --w-bottom-bar-space: 0rem")),
		css.GlobalMedia(css.LayerWhen, moving, "[data-toast-width]", css.Decls("transition: bottom"+how)),
		// On a phone several messages would leave no room for the question itself. The older ones come back
		// when it is answered, and Activity has the Undo of all of them.
		css.GlobalMedia(css.LayerWhen, ds.BelowMD, open+" > :not(:last-child)", css.Decls("display: none")),
	}
}
