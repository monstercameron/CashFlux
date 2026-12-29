// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"net/url"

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

// WayBack leads from a form back to the drawer that it was opened from, with everything that was chosen there.
type WayBack struct {
	rc   *router.Context
	kind func(words url.Values) DrawerKind
	// been are the addresses of the page, the present one last. The one before it is where Back of the browser leads.
	been []string
}

// NewWayBack follows the addresses of a page until ctx ends.
func NewWayBack(ctx context.Context, rc *router.Context, kind func(words url.Values) DrawerKind) *WayBack {
	w := &WayBack{rc: rc, kind: kind}
	rx.WatchSync(ctx, func(t *rx.Track) {
		at := rc.Location(t)
		w.arrive(at.Path + "?" + at.RawQuery)
	})
	return w
}

func (w *WayBack) arrive(at string) {
	last := len(w.been) - 1
	switch {
	case last >= 0 && w.been[last] == at:
	case last >= 1 && w.been[last-1] == at:
		w.been = w.been[:last]
	default:
		w.been = append(w.been, at)
	}
}

// Go leaves a form for the drawer it was opened from. It reports false when there is none, as for a form that was
// opened from the page itself or by its address. A form that follows another one was opened from the same drawer.
func (w *WayBack) Go() bool {
	before := len(w.been) - 2
	for i := before; i >= 0; i-- {
		switch at, _ := url.Parse(w.been[i]); w.kind(at.Query()) {
		case NoDrawer:
			return false
		case ReadingDrawer:
			if i == before {
				w.rc.Back() // a second entry for the same drawer would make Back show it twice
				return true
			}
			w.rc.Navigate(w.been[i], router.WithReplace(), router.WithScroll(false))
			return true
		}
	}
	return false
}
