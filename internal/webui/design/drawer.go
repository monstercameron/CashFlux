// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/anim"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/stopgap"
)

// The address says which drawer is open: OpenKey holds the id of a record, OpenNew for a new one, or
// a word for a drawer that is not about a record.
const (
	OpenKey = "open"
	OpenNew = "new"
)

// The words for the drawers that Filters and TimeShown bring along, and the ids of those. The
// page's own Drawer ignores them.
const (
	openFilters = "filters"
	filtersID   = "filters"
	openTime    = "time"
	timeID      = "time"
	recordID    = "record"
)

// drawerFor returns the id of the drawer that a word of the address opens.
func drawerFor(key string) string {
	switch key {
	case openFilters:
		return filtersID
	case openTime:
		return timeID
	}
	return recordID
}

// DrawerOpts parameterises Drawer.
type DrawerOpts struct {
	// Key says which record is open, usually from the address. Empty means the drawer is closed.
	Key rx.Getter[string]
	// Ready holds the drawer back until its contents can be drawn, usually Data.Ready. The caret
	// can only start in a field that is there when the drawer opens.
	Ready rx.Getter[bool]
	// IsForm, when non-nil, explicitly tells Drawer that a key opens a form or interactive tool
	// (so its body draws immediately with a neutral focus holder and key buffering).
	IsForm func(key string) bool
	// Close clears the key.
	Close func()
	Title func(key string) kit.Text
	Body  func(ctx context.Context, key string, close func()) h.Node
	// id sets the drawers with the filters and the time apart from the one with a record.
	id string
}

type drawerHoldKey struct{}
type drawerNarrowKey struct{}

// DrawerNarrow reports whether the drawer's owning viewport is below md, falling back to
// observers.MatchMedia(ctx, ds.BelowMD) outside a Drawer.
func DrawerNarrow(ctx context.Context) rx.Getter[bool] {
	if narrow, ok := ctx.Value(drawerNarrowKey{}).(rx.Getter[bool]); ok && narrow != nil {
		return narrow
	}
	return observers.MatchMedia(ctx, ds.BelowMD)
}

// drawerHold tracks saves and commands running inside an open drawer, so Escape, Cancel, or
// clicking outside does not ask about unsaved changes or abort an in-flight save. It also notifies
// startInForm when an inner design.Load finishes mounting form fields.
type drawerHold struct {
	active     sync.Map
	onLoaded   sync.Map
	waitHolder atomic.Bool
	// forms is how many forms are in the drawer.
	forms atomic.Int32
	// wanted reports that the address still has something for the drawer. While a press is being worked on it knows that
	// before shut does.
	wanted func() bool
	// shut reports that the drawer was closed, which its body outlives while it slides out.
	shut   rx.Getter[bool]
	holder *h.ElRef
}

// lastControl is the control of a form that the focus went to last.
type lastControl struct{ el atomic.Pointer[h.ElRef] }

func (c *lastControl) follow() h.Item {
	return h.Delegate("focusin", "input, select, textarea, button, a", func(e h.Event) { c.el.Store(e.MatchedEl()) })
}

// get returns nothing when nobody was in the form yet, or when what they were in is gone.
func (c *lastControl) get() *h.ElRef {
	if el := c.el.Load(); el != nil && el.IsConnected() {
		return el
	}
	return nil
}

func (h *drawerHold) busy() bool {
	if h == nil {
		return false
	}
	busy := false
	h.active.Range(func(_, fn any) bool {
		busy = fn.(rx.Getter[bool])(rx.Untracked())
		return !busy
	})
	return busy
}

func (h *drawerHold) notifyLoaded() {
	if h == nil {
		return
	}
	h.onLoaded.Range(func(_, fn any) bool {
		fn.(func())()
		return true
	})
}

// leftBehind reports whether nobody can see the part of the page at ctx any more: it is gone, or its
// drawer was closed.
func leftBehind(ctx context.Context) bool { return ctx.Err() != nil || drawerShut(ctx)(rx.Untracked()) }

// drawerShut reports whether the drawer around ctx was closed. Outside a drawer it never is.
func drawerShut(ctx context.Context) rx.Getter[bool] {
	if hold, _ := ctx.Value(drawerHoldKey{}).(*drawerHold); hold != nil && hold.shut != nil {
		return hold.shut
	}
	return rx.Const(false)
}

// holdForm says that a form is in the drawer around ctx, so that closing it leads back to where the form was opened.
func holdForm(ctx context.Context) {
	if hold, _ := ctx.Value(drawerHoldKey{}).(*drawerHold); hold != nil {
		hold.forms.Add(1)
		rx.OnCleanup(ctx, func() { hold.forms.Add(-1) })
	}
}

func holdDrawerClose(ctx context.Context, busy rx.Getter[bool]) {
	hold, ok := ctx.Value(drawerHoldKey{}).(*drawerHold)
	if !ok || hold == nil || busy == nil {
		return
	}
	hold.active.Store(&busy, busy)
	rx.OnCleanup(ctx, func() { hold.active.Delete(&busy) })
}

// shownPanel pairs a drawer key with the opening it belongs to so that reopening the same key
// before the closing slide-out finishes remounts a fresh body instead of reusing a closed form.
type shownPanel struct {
	turn int
	key  string
}

// Drawer shows a record or a form beside the page, and from the bottom edge on a phone. Every way
// to close it goes through Close, so that a form with unsaved changes can ask first and stay.
func Drawer(ctx context.Context, o DrawerOpts) h.Node {
	if o.id == "" {
		o.id = recordID
	}
	holder := &h.ElRef{}
	hold := &drawerHold{holder: holder, wanted: func() bool { return o.Key(rx.Untracked()) != "" }}
	narrow := observers.MatchMedia(ctx, ds.BelowMD)
	rt := Use(ctx)
	open := rx.New(false)
	hold.shut = func(t *rx.Track) bool { return !open.Get(t) }
	shown := rx.New(shownPanel{}) // stays while the drawer slides out
	anchor := &h.ElRef{}
	leaving := holdWhileLeaving(ctx)
	rx.OnCleanup(ctx, func() {
		if open.Peek() {
			rt.openDrawers.Add(-1)
		}
	})
	rx.WatchSync(ctx, func(t *rx.Track) {
		key := o.Key(t)
		if o.Ready != nil && !o.Ready(t) || drawerFor(key) != o.id {
			key = ""
		}
		if key != "" {
			turn := shown.Peek().turn
			if !open.Peek() {
				rt.openDrawers.Add(1)
				turn++
				if !deferDrawerBody(o, key) {
					if rt.keys.takeCancelled() {
						rt.openDrawers.Add(-1)
						rx.After(ctx, 0, o.Close)
						return
					}
					rt.keys.armIfIdle(ctx, anchor)
				} else {
					rt.keys.disarm()
				}
			}
			shown.Set(shownPanel{turn: turn, key: key})
		} else if open.Peek() {
			rt.openDrawers.Add(-1)
			closedKey := shown.Peek().key
			rt.keys.disarm()
			leaving()
			rx.After(ctx, 0, func() { restoreDrawerFocus(anchor, closedKey) })
			// The drawer itself gives the focus back a moment later. For one opened by its address that is the top of the page.
			rx.After(ctx, settling, func() { restoreDrawerFocus(anchor, closedKey) })
		}
		open.Set(key != "")
	})
	return h.Fragment(
		h.Span(h.Attr("hidden", ""), h.Ref(anchor), h.If(open.Get, rt.keys.listen)),
		drawerSurface(ctx, widgets.DrawerOpts{
			Edge: widgets.EdgeEnd, NarrowEdge: widgets.EdgeBottom, Height: widgets.SheetHeightTall,
			SurfaceOpts: widgets.SurfaceOpts{
				Common: kit.Common{ID: o.id}, Open: open, Width: widgets.WidthLg, Dismissible: true, CloseOnOutside: true,
				InitialFocus: holder,
				BeforeClose: func(widgets.CloseReason) bool {
					if hold.busy() {
						return false
					}
					if hold.forms.Load() > 0 {
						homeward(context.WithValue(ctx, drawerHoldKey{}, hold), o.Close)()
					} else {
						o.Close()
					}
					return false
				},
				Title: kit.Fn(func(t *rx.Track) string { return o.Title(shown.Get(t).key).Getter(ctx)(t) }),
				Body: func(ctx context.Context) h.Node {
					return drawerBody(ctx, o, rt, shown, hold, holder, narrow)
				},
			},
		}),
	)
}

// slowDrawerDelay is how long a deferred record drawer stays blank before showing skeleton lines
// (R7-7-8: "Nothing for 150 ms, then skeletons").
const slowDrawerDelay = 150 * time.Millisecond

var afterDrawerFirstPaint = stopgap.AfterFirstPaint
var drawerSurface = widgets.Drawer

func deferDrawerBody(o DrawerOpts, key string) bool {
	if o.IsForm != nil && o.IsForm(key) {
		return false
	}
	return deferRecordBody(o.id, key)
}

func drawerBody(ctx context.Context, o DrawerOpts, rt *Runtime, shown *rx.Signal[shownPanel], hold *drawerHold, holder *h.ElRef, narrow rx.Getter[bool]) h.Node {
	isRecord := deferDrawerBody(o, shown.Peek().key)
	hold.waitHolder.Store(!isRecord)
	bodyReady := rx.New(!isRecord)
	slow := rx.New(false)
	if isRecord {
		afterDrawerFirstPaint(ctx, func() { bodyReady.Set(true) })
		rx.After(ctx, slowDrawerDelay, func() {
			if !bodyReady.Peek() {
				slow.Set(true)
			}
		})
	}
	content := h.IfElse(bodyReady.Get, func(ctx context.Context) h.Node {
		return h.Key(shown.Get, func(ctx context.Context, at shownPanel) h.Node {
			bodyCtx := context.WithValue(context.WithValue(ctx, drawerHoldKey{}, hold), drawerNarrowKey{}, narrow)
			return h.Div(startInForm(bodyCtx), o.Body(bodyCtx, at.key, o.Close))
		})
	}, func(ctx context.Context) h.Node {
		return h.If(slow.Get, func(ctx context.Context) h.Node {
			return widgets.Skeleton(ctx, widgets.SkeletonOpts{Lines: 6})
		})
	})
	if isRecord {
		return content
	}
	caret := &lastControl{}
	forward := func() {
		if !holder.IsConnected() {
			return
		}
		opening := hold.waitHolder.Swap(false)
		if control := caret.get(); control != nil {
			// A tap on an empty spot of the form comes here too, and moves nobody to another field.
			if opening {
				control.Focus()
			}
			return
		}
		if holder.Find("[data-record]") != nil {
			rt.keys.disarm()
			focusDrawerClose(holder)
			return
		}
		if holder.Find("input, select, textarea") == nil && holder.Find(`[aria-busy="true"]`) != nil {
			return
		}
		if field := firstField(holder); field != nil && field.IsConnected() {
			rt.keys.deliver(field)
			return
		}
		rt.keys.disarm()
		focusDrawerClose(holder)
	}
	return h.Div(
		drawerHoldStyle.Sheet(),
		h.ID(a11y.UseID(ctx, "drawer-hold")),
		h.Ref(holder),
		h.TabIndex(-1),
		h.Data("drawer-hold", ""),
		h.OnFocus(func(h.Event) { forward() }),
		caret.follow(),
		content,
	)
}

// focusDrawerClose moves focus off the invisible holder to the drawer's Close button when a
// non-deferred drawer opens a read-only record or a body without fields.
func focusDrawerClose(from *h.ElRef) {
	drawer := from.Closest(`[role="dialog"]`)
	if drawer == nil || !drawer.IsConnected() {
		return
	}
	if btn := drawer.Find("button"); btn != nil && btn.IsConnected() {
		btn.Focus()
	}
}

// restoreDrawerFocus moves focus to the closed record's row when the drawer's opener belonged to
// another page and focus fell back to body, main or the title of the page.
func restoreDrawerFocus(anchor *h.ElRef, key string) {
	if anchor == nil || key == "" || !anchor.IsConnected() {
		return
	}
	root := anchor.Closest("body")
	if root == nil || !root.IsConnected() {
		return
	}
	if !focusLost(root) && !hasFocus(root.Find("h1")) {
		return
	}
	focusRow(root, key)
}

func focusRow(root *h.ElRef, key string) {
	keys := []string{key}
	if _, rest, ok := strings.Cut(key, " "); ok && rest != "" {
		keys = append(keys, rest)
	}
	if q, err := url.ParseQuery(strings.TrimPrefix(key, "?")); err == nil {
		if id := q.Get(OpenKey); id != "" {
			keys = append(keys, id)
		}
	}
	var partial *h.ElRef
	for _, row := range root.FindAll("[data-row]") {
		id := row.Data("row")
		exact, prefix := false, false
		for _, k := range keys {
			if id == k {
				exact = true
				break
			}
			if strings.HasPrefix(id, k+" ") {
				prefix = true
			}
		}
		if !exact && !prefix {
			continue
		}
		target := row.Find(`[data-control="title"]`)
		if target == nil || !target.IsConnected() {
			continue
		}
		if exact {
			target.Focus()
			return
		}
		if partial == nil {
			partial = target
		}
	}
	if partial != nil {
		partial.Focus()
	}
}

// holdWhileLeaving returns what a drawer calls when it closes. Until it is out of sight it keeps what
// it shows, or a record that was just deleted would say on its way out that it no longer exists.
func holdWhileLeaving(ctx context.Context) func() {
	still, refresh := anim.MotionPreference(ctx), Use(ctx).refresh
	return func() {
		if still(rx.Untracked()) {
			return
		}
		release := refresh.hold()
		rx.OnCleanup(ctx, release)
		rx.After(ctx, ds.Duration("--fw-duration-slow"), release)
	}
}

// startInFirstField moves the caret from the close button, where the widget puts it, to the first
// field. It waits until the drawer is open, because opening moves the focus. InitialFocus cannot
// do this: it needs the field itself, which the form keeps to itself.
func startInFirstField(ctx context.Context) h.Item {
	return h.OnMount(func(_ context.Context, body *h.ElRef) {
		rx.After(ctx, 0, func() { firstField(body).Focus() })
	})
}

// startInForm does so in a drawer that is all form. A record is there to be read first: the caret
// stays at its top, or the drawer would open scrolled down to a field at its end.
// StartInForm moves focus to the first field once a swapped drawer view mounts (when it is not a
// read-only record view).
func StartInForm(ctx context.Context) h.Item { return startInForm(ctx) }

func startInForm(ctx context.Context) h.Item {
	caret := &lastControl{} // of this form only: the button that brought it may still be beside it
	return h.Items(caret.follow(), h.OnMount(func(_ context.Context, body *h.ElRef) {
		rt, hasRT := rx.Use(ctx, runtimeKey)
		var keys *keyHold
		if hasRT {
			keys = rt.keys
		}
		hold, _ := ctx.Value(drawerHoldKey{}).(*drawerHold)
		var focusedOnce bool
		var focusMu sync.Mutex
		focus := func(fromLoad, fallback bool) {
			if !body.IsConnected() {
				return
			}
			// Somebody may be in another field before a slow computer gets here. What they type next
			// belongs there.
			if caret.get() != nil {
				return
			}
			focusMu.Lock()
			if fromLoad && focusedOnce {
				focusMu.Unlock()
				return
			}
			focusMu.Unlock()
			if body.Find("[data-record]") == nil {
				if focusFormBody(body, hold, keys, fromLoad, fallback) {
					focusMu.Lock()
					focusedOnce = true
					focusMu.Unlock()
				}
				return
			}
			// While the drawer opens its own focus is still to come, and goes to Close. A button of the record that
			// had it before would leave the drawer scrolled down to that button.
			if !fallback && hold != nil && hold.waitHolder.Load() {
				return
			}
			focusMu.Lock()
			focusedOnce = true
			focusMu.Unlock()
			focusRecordBody(body, hold, keys)
		}
		if hold != nil {
			token := new(byte)
			hold.onLoaded.Store(token, func() { rx.After(ctx, 0, func() { focus(true, false) }) })
			rx.OnCleanup(ctx, func() { hold.onLoaded.Delete(token) })
		}
		rx.After(ctx, 0, func() { focus(false, false) })
		rx.After(ctx, 300*time.Millisecond, func() {
			if hold != nil && hold.waitHolder.Load() {
				focus(false, true)
			}
		})
	}))
}

// focusFormBody moves focus from the neutral holder to the first field of a mounted form drawer
// (or to the Close button if no field exists), returning true when focus landed on a field.
func focusFormBody(body *h.ElRef, hold *drawerHold, keys *keyHold, fromLoad, fallback bool) bool {
	// If a form is still loading its fields via design.Load, keep focus on the neutral holder and
	// keep buffering typed keys until the loaded sheet mounts.
	if body.Find("input, select, textarea") == nil && body.Find(`[aria-busy="true"]`) != nil {
		return false
	}
	// On initial open of a form drawer, let the dialog's FocusTrap land on the neutral holder first
	// (which forwards synchronously in OnFocus) so FocusTrap never steals focus back from the first
	// field after keyHold is disarmed.
	if !fromLoad && !fallback && hold != nil && hold.waitHolder.Load() && hold.holder != nil && !hasFocus(hold.holder) {
		return false
	}
	field := firstField(body)
	if field == nil || !field.IsConnected() {
		if hold != nil && hold.holder != nil && hasFocus(hold.holder) {
			hold.waitHolder.Store(false)
			if keys != nil {
				keys.disarm()
			}
			focusDrawerClose(body)
		}
		return false
	}
	if hold != nil {
		hold.waitHolder.Store(false)
	}
	if keys != nil {
		keys.deliver(field)
	} else {
		field.Focus()
	}
	return true
}

// focusRecordBody disarms key buffering for a read-only record drawer and keeps focus off the
// invisible holder or body.
func focusRecordBody(body *h.ElRef, hold *drawerHold, keys *keyHold) {
	if keys != nil {
		keys.disarm()
	}
	if hold != nil && hold.holder != nil && hasFocus(hold.holder) {
		hold.waitHolder.Store(false)
		focusDrawerClose(body)
		return
	}
	// A swapped read-only record view (e.g. closing an in-drawer edit/remove/rename view) must not
	// leave focus stranded on body while the drawer stays open.
	if root := body.Closest("body"); root != nil && root.IsConnected() && focusLost(root) {
		if drawer := body.Closest(`[role="dialog"]`); drawer != nil && drawer.IsConnected() {
			focusDrawerFallback(drawer, func() bool { return focusLost(root) })
		}
	}
}

// focusDrawerFallback focuses the first genuinely focusable element inside a drawer when a swapped
// read-only record view would leave focus stranded on body. Bare headings without tabindex are skipped.
func focusDrawerFallback(drawer *h.ElRef, stillLost func() bool) *h.ElRef {
	for _, sel := range []string{
		"[data-record] button",
		"[data-record] a[href]",
		"[data-record] input, [data-record] select, [data-record] textarea",
		"[data-record] [tabindex]",
		"button",
		"a[href]",
		"input, select, textarea",
		"[tabindex]",
	} {
		if target := drawer.Find(sel); target != nil && target.IsConnected() {
			target.Focus()
			if stillLost == nil || !stillLost() {
				return target
			}
		}
	}
	return nil
}

// firstField is where filling in begins. A form may name one field via data-start-field; otherwise
// it is the first enabled control. Of radio buttons that is the chosen one, as with Tab, or the
// arrow keys would start from another choice than the one that is made.
func firstField(body *h.ElRef) *h.ElRef {
	if holder := body.Find(`[data-start-field]`); holder != nil {
		if name := holder.Data("start-field"); name != "" {
			if target := fieldByName(holder, name); target != nil && target.IsConnected() && !target.Closest("[disabled]").IsConnected() {
				return target
			}
		}
	}
	const radio = `input[type="radio"]`
	first := firstEnabled(body, "input, select, textarea")
	if first == nil {
		return firstEnabled(body, "button, a[href]")
	}
	if group := first.Closest(radio).Closest("fieldset"); group != nil {
		if chosen := chosenIn(group); chosen != nil {
			return chosen
		}
	}
	return first
}

// firstEnabled passes over what cannot take the focus, such as "Up" on the first line of an order.
func firstEnabled(body *h.ElRef, selector string) *h.ElRef {
	for _, el := range body.FindAll(selector) {
		if el.IsConnected() && !el.Closest("[disabled]").IsConnected() {
			return el
		}
	}
	return nil
}

// Gone is shown in a drawer whose record no longer exists.
func Gone(ctx context.Context, close func()) h.Node {
	return EmptyState(ctx, widgets.EmptyOpts{
		Compact: true, HeadingLevel: 3, Title: kit.Msg("web.gone.title"), Text: kit.Msg("web.gone.text"),
		Actions: []widgets.Action{{ID: "close", Label: kit.Msg("web.gone.close"), Variant: kit.Secondary, OnClick: close}},
	})
}
