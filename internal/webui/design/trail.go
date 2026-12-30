// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"sync"

	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// trail knows from which page somebody came to the present one. A page itself cannot: it begins when somebody arrives.
type trail struct {
	mu sync.Mutex
	at string // the page
	// arrived is the address the page was opened with, and from the one before it on another page. from is empty when
	// nobody can say what lies behind, as for a typed address, after a reload and after Back.
	arrived, from string
	last          string
}

// FollowAddress lets a form that was opened from another page lead back there. The layout that stands around every page
// calls it once.
func FollowAddress(ctx context.Context, rc *router.Context) {
	way := Use(ctx).trail
	rx.WatchSync(ctx, func(t *rx.Track) {
		at := rc.Location(t)
		way.move(at.Path, addressAt(at), rc.Arrival() == router.ArrivedByLink)
	})
}

func addressAt(at router.Location) string { return at.Path + "?" + at.RawQuery }

func (w *trail) move(page, address string, byLink bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if page != w.at {
		w.from = ""
		if byLink {
			w.from = w.last
		}
		w.at, w.arrived = page, address
	}
	w.last = address
}

// before is the address on another page that led to this one, or "".
func (w *trail) before(address string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if address != w.arrived {
		return ""
	}
	return w.from
}

// LeaveForm is the way out of a form that shows the record of the form afterwards: a form that was opened from another
// page leads back there instead. A form that closes its drawer does that without it.
func LeaveForm(ctx context.Context, otherwise func()) func() {
	return func() {
		rc := router.From(ctx)
		if rc != nil && Use(ctx).trail.before(addressAt(rc.Location(rx.Untracked()))) != "" {
			rc.Back()
			return
		}
		otherwise()
	}
}

// homeward makes the way out of a form lead on to the page that the form was opened from. close is what the page does; it
// is left alone when it does not close the drawer, or opens another one in its place.
func homeward(ctx context.Context, close func()) func() {
	hold, _ := ctx.Value(drawerHoldKey{}).(*drawerHold)
	rc := router.From(ctx)
	if close == nil || hold == nil || rc == nil {
		return close
	}
	return func() {
		form := rc.Location(rx.Untracked())
		close()
		now := rc.Location(rx.Untracked())
		if now.Path == form.Path && addressAt(now) != addressAt(form) && !hold.wanted() && Use(ctx).trail.before(addressAt(form)) != "" {
			rc.Back()
		}
	}
}
