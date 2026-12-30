// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"net/url"
	"runtime"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// DrawerKind is what the address of a page has open.
type DrawerKind int

// The kinds of drawers: none, one to read, such as a record or a list, and a form.
const (
	NoDrawer DrawerKind = iota
	ReadingDrawer
	FormDrawer
)

// WayBack leads from a form back to the drawer that it was opened from, with everything that was chosen there, or to
// the other page it was opened from.
type WayBack struct {
	ctx   context.Context
	rt    *Runtime
	trail *trail
	rc    *router.Context
	kind  func(words url.Values) DrawerKind
	// been are the addresses of the page, the present one last. The one before it is where Back of the browser leads.
	been []string

	dropMu      sync.Mutex
	pendingDrop string
	dropGen     uint64
	recoverTo   string
	recoverGen  uint64
}

// stepBack is a variable for tests that verify Back is not issued while a form is dirty.
var stepBack = func(rc *router.Context) { rc.Back() }

// NewWayBack follows the addresses of a page until ctx ends.
func NewWayBack(ctx context.Context, rc *router.Context, kind func(words url.Values) DrawerKind) *WayBack {
	rt := Use(ctx)
	w := &WayBack{ctx: ctx, rt: rt, trail: rt.trail, rc: rc, kind: kind}
	rt.wayBacks.Store(w, w)
	rx.OnCleanup(ctx, func() { rt.wayBacks.Delete(w) })
	rx.WatchSync(ctx, func(t *rx.Track) {
		at := rc.Location(t)
		w.arrive(addressAt(at))
	})
	return w
}

func (w *WayBack) arrive(at string) {
	var recoverDest string
	w.dropMu.Lock()
	if w.pendingDrop != "" && w.pendingDrop != at {
		w.pendingDrop = ""
		w.dropGen++
	}
	if w.recoverTo != "" {
		dest := w.recoverTo
		w.recoverTo = ""
		w.recoverGen++
		if at != dest {
			recoverDest = dest
		}
	}
	w.dropMu.Unlock()
	last := len(w.been) - 1
	switch {
	case last >= 0 && w.been[last] == at:
	case last >= 1 && w.been[last-1] == at:
		w.been = w.been[:last]
	default:
		w.been = append(w.been, at)
	}
	if recoverDest != "" {
		// Direct browser Back -> Stay caused router.revertTo to overwrite the reading-drawer
		// history slot, so dropping a suspected duplicate stepped back past it. Re-push dest.
		w.rc.Navigate(recoverDest, router.WithScroll(false))
	}
}

// Go leaves a form for the drawer or the other page it was opened from. It reports false when there is none, as for a
// form that was opened from the page itself or by its address. A form that follows another one was opened from the same place.
func (w *WayBack) Go() bool {
	before := len(w.been) - 2
	if w.backToDrawer(before) {
		return true
	}
	return w.leavePage(before)
}

func (w *WayBack) backToDrawer(before int) bool {
	for i := before; i >= 0; i-- {
		switch at, _ := url.Parse(w.been[i]); w.kind(at.Query()) {
		case NoDrawer:
			return false
		case ReadingDrawer:
			if i == before {
				if w.rt != nil && w.rt.Unsaved() {
					dest := w.been[i]
					// Replace rather than calling Back while dirty: in browsers a blocked history.back()
					// overwrites the previous entry with the form URL, losing the reading drawer after Stay.
					w.rc.Navigate(dest, router.WithReplace(), router.WithScroll(false))
					if addressAt(w.rc.Location(rx.Untracked())) == dest {
						w.dropMu.Lock()
						w.dropGen++
						gen := w.dropGen
						w.pendingDrop = dest
						w.dropMu.Unlock()
						w.scheduleDropDup(dest, gen, 0, 125)
					}
					return true
				}
				stepBack(w.rc) // a second entry for the same drawer would make Back show it twice
				return true
			}
			w.rc.Navigate(w.been[i], router.WithReplace(), router.WithScroll(false))
			return true
		}
	}
	return false
}

// scheduleDropDup waits for an async drawer reload to unmount the left form before stepping Back
// off the duplicate reading-drawer history slot, without ever issuing Back while dirty.
func (w *WayBack) scheduleDropDup(dest string, gen uint64, delay time.Duration, left int) {
	rx.After(w.ctx, delay, func() {
		w.dropMu.Lock()
		active := w.pendingDrop == dest && w.dropGen == gen
		w.dropMu.Unlock()
		if !active {
			return
		}
		if addressAt(w.rc.Location(rx.Untracked())) != dest {
			w.dropMu.Lock()
			if w.dropGen == gen {
				w.pendingDrop = ""
				w.dropGen++
			}
			w.dropMu.Unlock()
			return
		}
		if !w.rt.Unsaved() {
			w.dropMu.Lock()
			if w.pendingDrop != dest || w.dropGen != gen {
				w.dropMu.Unlock()
				return
			}
			w.pendingDrop = ""
			w.dropGen++
			w.recoverTo = dest
			w.recoverGen++
			rgen := w.recoverGen
			w.dropMu.Unlock()
			stepBack(w.rc)
			if runtime.GOOS == "js" {
				// Browser history.back() dispatches popstate asynchronously; expire recoverTo
				// shortly after so an intentional later Back is never bounced forward.
				rx.After(w.ctx, 250*time.Millisecond, func() {
					w.dropMu.Lock()
					if w.recoverGen == rgen {
						w.recoverTo = ""
						w.recoverGen++
					}
					w.dropMu.Unlock()
				})
			} else {
				w.dropMu.Lock()
				if w.recoverGen == rgen {
					w.recoverTo = ""
					w.recoverGen++
				}
				w.dropMu.Unlock()
			}
			return
		}
		if left > 0 {
			w.scheduleDropDup(dest, gen, 16*time.Millisecond, left-1)
			return
		}
		w.dropMu.Lock()
		if w.dropGen == gen {
			w.pendingDrop = ""
			w.dropGen++
		}
		w.dropMu.Unlock()
	})
}

// backToRecord returns from a form drawer to the reading drawer it was opened from, if any.
// Unlike Go, it does not navigate away to another page; the drawer's Close handles that.
func backToRecord(ctx context.Context) bool {
	rc := router.From(ctx)
	if rc == nil {
		return false
	}
	current := rc.Location(rx.Untracked())
	currentAddr := addressAt(current)
	var hit *WayBack
	Use(ctx).wayBacks.Range(func(_, v any) bool {
		w := v.(*WayBack)
		if w.rc == rc && len(w.been) >= 2 && w.been[len(w.been)-1] == currentAddr {
			hit = w
			return false
		}
		return true
	})
	if hit == nil {
		return false
	}
	if query, err := url.ParseQuery(current.RawQuery); err != nil || hit.kind(query) != FormDrawer {
		return false
	}
	return hit.backToDrawer(len(hit.been) - 2)
}

// leavePage goes back to the page that led to the first of the forms.
func (w *WayBack) leavePage(before int) bool {
	if w.trail == nil || len(w.been) == 0 {
		return false
	}
	from := w.trail.before(w.been[0])
	switch {
	case from == "":
		return false
	case before < 0:
		w.rc.Back()
	default:
		w.rc.Navigate(from, router.WithReplace())
	}
	return true
}
