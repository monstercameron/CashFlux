// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"sync"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"
)

// Marks on a list's elements. A row has data-row and a group data-group, both with their id. A
// control has data-control with its name, so that the focus can move to the same one of another
// row. What the arrow keys visit has data-walk with an id of its own.
const (
	controlKey = "control"
	walkKey    = "walk"
	// headControl is the control of a group's heading.
	headControl = "heading"
)

// rowOf is the id of the row around a control, or empty. The Stack of Widgets has data-row as well, for its direction,
// and a button in one is only in a row when the list around both says so.
func rowOf(el *h.ElRef) string {
	row := el.Closest("[data-row]")
	if isStack(row) {
		row = el.Closest("li[data-row]")
	}
	return row.Data("row")
}

// rowsIn are the rows inside of an element, without the Stacks.
func rowsIn(el *h.ElRef) []*h.ElRef { return slices.DeleteFunc(el.FindAll("[data-row]"), isStack) }

// isStack knows a Stack by data-wrap, which every one has and no row.
func isStack(el *h.ElRef) bool { return el.Data("wrap") != "" }

// windowSize is a variable for the tests.
var windowSize = observers.ViewportSize

// place is where a control is. The heading of a group has no row.
type place struct{ group, row, control string }

func (p place) sameRow(q place) bool { return p.group == q.group && p.row == q.row }

// focusKeeper keeps the keyboard focus in a list whose rows come, go and move. The browser drops
// the focus when the element that has it leaves the page, or only changes its position.
type focusKeeper struct {
	ctx  context.Context
	list *h.ElRef
	held guarded[*holding] // nil while the focus is elsewhere
	// lastRows is the latest ordered list of row/heading places for restoring focus after key actions.
	lastRows guarded[[]place]
	// selection is nil for a list without one.
	selection *Selection
	keys      map[string]func(id string)
	// onMore expands progressively mounted rows; it returns true if any were still pending.
	onMore func() bool
	// window is asked for when it is needed. The browser lays out the page to answer, and while a page is built
	// it would do so again for every list.
	window func() rx.Getter[observers.SizeEntry]
}

// holding is the control that has the focus.
type holding struct {
	place
	el *h.ElRef
}

// newFocusKeeper returns what keeps the focus in one list. It comes before the rows, which tell it of their
// menus; keep then ties it to the element of the list.
func newFocusKeeper(ctx context.Context, selection *Selection, keys map[string]func(id string)) *focusKeeper {
	k := &focusKeeper{ctx: ctx, list: &h.ElRef{}, selection: selection, keys: keys, window: sync.OnceValue(func() rx.Getter[observers.SizeEntry] { return windowSize(ctx) })}
	if selection != nil {
		selection.list.set(k.list)
	}
	return k
}

// opens returns what a row does when its menu opens or closes. A row that changed in the meantime is
// drawn anew when the menu closes, see heldShape, and the button that had the focus is a new one then.
func (k *focusKeeper) opens(ctx context.Context, open *rx.Signal[bool]) func(bool) {
	return func(now bool) {
		held := k.held.get() // before the old button leaves
		open.Set(now)
		if !now && held != nil {
			rx.AfterCommit(ctx, func() { k.restore(held.el, []place{held.place}, false) })
		}
	}
}

// keep returns what a list's element needs. rows are the places of its rows and headings from top to
// bottom; a folded group has only its heading.
func (k *focusKeeper) keep(ctx context.Context, rows rx.Getter[[]place]) h.Item {
	rx.WatchSync(ctx, func(t *rx.Track) {
		now := rows(t)
		before := k.lastRows.swap(now)
		if held := k.held.get(); held != nil {
			moved := indexOf(before, held.place) != indexOf(now, held.place)
			candidates := successors(before, now, held.place)
			rx.AfterCommit(ctx, func() { k.restore(held.el, candidates, moved) })
		}
	})
	return h.Group(h.Ref(k.list),
		h.Delegate("focusin", "[data-"+controlKey+"]", func(e h.Event) {
			k.hold(placeOf(e.MatchedEl()), e.MatchedEl())
		}),
		h.Delegate("focusout", "[data-"+controlKey+"]", func(h.Event) { k.held.set(nil) }),
		h.Delegate("keydown", "[data-"+walkKey+"]", k.walk))
}

func (k *focusKeeper) hold(at place, el *h.ElRef) { k.held.set(&holding{at, el}) }

func placeOf(el *h.ElRef) place {
	return place{el.Closest("[data-group]").Data("group"), rowOf(el), el.Data(controlKey)}
}

func indexOf(rows []place, p place) int {
	return slices.IndexFunc(rows, func(q place) bool { return q.sameRow(p) })
}

// successors are the places that may take the focus over from held, best first: the same row, the
// next ones of its group, the ones before, the group's heading, then whatever is left.
func successors(before, now []place, held place) []place {
	out := []place{held}
	at := indexOf(before, held)
	if held.row != "" && at >= 0 {
		after, earlier := slices.Clone(before[at+1:]), slices.Clone(before[:at])
		slices.Reverse(earlier)
		for _, p := range slices.Concat(after, earlier) {
			if p.group == held.group && p.row != "" {
				out = append(out, place{p.group, p.row, held.control})
			}
		}
	}
	out = append(out, place{group: held.group, control: headControl})
	for _, p := range now {
		out = append(out, place{p.group, p.row, held.control})
	}
	return slices.DeleteFunc(out, func(p place) bool { return indexOf(now, p) < 0 })
}

// restore gives the focus back when a change took it.
func (k *focusKeeper) restore(from *h.ElRef, candidates []place, moved bool) {
	if from.IsConnected() && !moved {
		return
	}
	if moved && len(candidates) > 1 && k.outOfSight(candidates[0]) {
		candidates = append(slices.Clone(candidates[1:]), candidates[0])
	}
	for _, p := range candidates {
		if k.focus(p) {
			return
		}
	}
}

// outOfSight reports that a row went to a place outside of the window. The focus would scroll the page there: a
// payment that gets its category leaves the ones that need one, and whoever goes on with the next is a thousand
// pixels further down.
func (k *focusKeeper) outOfSight(p place) bool {
	el, window := k.find(p), k.window()(rx.Untracked()).Height
	if el == nil || window <= 0 {
		return false
	}
	at := el.BoundingRect()
	return at.Top+at.Height <= 0 || at.Top >= window
}

// focus moves the focus to a place, and reports whether that is there.
func (k *focusKeeper) focus(p place) bool {
	el := k.find(p)
	if el == nil {
		return false
	}
	el.Focus()
	k.hold(p, el)
	return true
}

// find returns the control at a place, or the first one of its row when that one is not there or disabled.
func (k *focusKeeper) find(p place) *h.ElRef {
	var first *h.ElRef
	for _, el := range k.list.FindAll("[data-" + controlKey + "]") {
		at := placeOf(el)
		if !at.sameRow(p) {
			continue
		}
		if at.control == p.control && !el.Closest("[disabled]").IsConnected() {
			return focusable(el)
		}
		if first == nil && !el.Closest("[disabled]").IsConnected() {
			first = focusable(el)
		}
	}
	return first
}

// focusable is the button of a menu, whose mark is on the element around the button and the popup.
func focusable(el *h.ElRef) *h.ElRef {
	if el.Data(controlKey) == menuControl {
		return el.Find("button")
	}
	return el
}

// watchRowShape restores focus if a row's internal cell DOM is rebuilt while it holds focus.
func (k *focusKeeper) watchRowShape(ctx context.Context, id string, shape rx.Getter[string]) {
	first, prev := true, ""
	rx.WatchSync(ctx, func(t *rx.Track) {
		now := shape(t)
		if first {
			first, prev = false, now
			return
		}
		if now == prev {
			return
		}
		prev = now
		held := k.held.get()
		if held == nil || held.row != id {
			return
		}
		at, from, before := held.place, held.el, k.lastRows.get()
		rx.AfterCommit(ctx, func() { k.restoreAfterKey(from, at, before) })
	})
}

func (k *focusKeeper) restoreAfterKey(from *h.ElRef, at place, before []place) {
	body := k.list.Closest("body")
	known := body != nil && body.IsConnected()
	if from.IsConnected() && !known || known && !focusLost(body) {
		return
	}
	if k.outOfSight(at) {
		return // it moved, and keep passes the focus on
	}
	candidates := successors(before, k.lastRows.get(), at)
	k.restore(from, candidates, false)
}

// walk moves the focus with the arrow keys, Home and End.
func (k *focusKeeper) walk(e h.Event) {
	if row := placeOf(e.MatchedEl()).row; row != "" && SingleKeysEnabled(k.ctx)(rx.Untracked()) {
		at, from, before := placeOf(e.MatchedEl()), e.MatchedEl(), k.lastRows.get()
		if pressKey(e, row, k.keys) {
			rx.AfterCommit(k.ctx, func() { k.restoreAfterKey(from, at, before) })
			return
		}
	}
	if e.CtrlKey() || e.MetaKey() || e.AltKey() || k.selectKey(e) || e.ShiftKey() {
		return
	}
	stops := k.list.FindAll("[data-" + walkKey + "]")
	at := slices.IndexFunc(stops, func(el *h.ElRef) bool { return el.Data(walkKey) == e.MatchedEl().Data(walkKey) })
	to, ok := map[string]int{"ArrowDown": at + 1, "ArrowUp": at - 1, "Home": 0, "End": len(stops) - 1}[e.Key()]
	if !ok {
		return
	}
	e.PreventDefault() // the page would scroll as well
	if (e.Key() == "End" || (e.Key() == "ArrowDown" && at == len(stops)-1)) && k.onMore != nil && k.onMore() {
		key := e.Key()
		rx.AfterCommit(k.ctx, func() {
			all := k.list.FindAll("[data-" + walkKey + "]")
			if len(all) == 0 {
				return
			}
			target := len(all) - 1
			if key == "ArrowDown" && at+1 < len(all) {
				target = at + 1
			}
			all[target].Focus()
		})
		return
	}
	if to >= 0 && to < len(stops) {
		stops[to].Focus()
	}
}
