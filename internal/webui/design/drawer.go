// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// The address says which drawer is open: OpenKey holds the id of a record, OpenNew for a new one, or
// a word for a drawer that is not about a record.
const (
	OpenKey = "open"
	OpenNew = "new"
)

// DrawerOpts parameterises Drawer.
type DrawerOpts struct {
	// Key says which record is open, usually from the address. Empty means the drawer is closed.
	Key rx.Getter[string]
	// Ready holds the drawer back until its contents can be drawn, usually Data.Ready. The caret
	// can only start in a field that is there when the drawer opens.
	Ready rx.Getter[bool]
	// Close clears the key.
	Close func()
	Title func(key string) kit.Text
	Body  func(ctx context.Context, key string, close func()) h.Node
}

// Drawer shows a record or a form beside the page, and from the bottom edge on a phone.
func Drawer(ctx context.Context, o DrawerOpts) h.Node {
	narrow := observers.MatchMedia(ctx, ds.BelowMD)
	open, fromBottom := rx.New(false), rx.New(false)
	shown := rx.New("") // stays while the drawer slides out
	rx.WatchSync(ctx, func(t *rx.Track) {
		key := o.Key(t)
		if o.Ready != nil && !o.Ready(t) {
			key = ""
		}
		if key != "" {
			// The edge is chosen on opening: turning a phone must not lose what was typed.
			if !open.Peek() {
				fromBottom.Set(narrow(rx.Untracked()))
			}
			shown.Set(key)
		}
		open.Set(key != "")
	})
	// Escape goes through Close, so that a form with unsaved changes can ask first and stay. The
	// widget would close before anybody could ask: monstercameron/GoWebFrameWidgets#195.
	h.DelegateDocument(ctx, "keydown", widgets.DefaultPortal, func(e h.Event) {
		if open.Peek() && e.Key() == "Escape" && !e.DefaultPrevented() {
			o.Close()
		}
	})
	return h.Key(fromBottom.Get, func(ctx context.Context, bottom bool) h.Node {
		edge, height := widgets.EdgeEnd, widgets.SheetHeightDefault
		if bottom {
			edge, height = widgets.EdgeBottom, widgets.SheetHeightTall
		}
		return widgets.Drawer(ctx, widgets.DrawerOpts{
			Edge: edge, Height: height,
			SurfaceOpts: widgets.SurfaceOpts{
				Common: kit.Common{ID: "record"},
				// No close button: a form has Cancel, and the caret then starts in its first field.
				Open: open, KeepOnEscape: true,
				Title: kit.Fn(func(t *rx.Track) string { return o.Title(shown.Get(t)).Getter(ctx)(t) }),
				Body: func(context.Context) h.Node {
					return h.Key(shown.Get, func(ctx context.Context, key string) h.Node { return o.Body(ctx, key, o.Close) })
				},
			},
		})
	})
}

// Gone is shown in a drawer whose record no longer exists.
func Gone(ctx context.Context, close func()) h.Node {
	return widgets.EmptyState(ctx, widgets.EmptyOpts{
		Compact: true, HeadingLevel: 3, Title: kit.Msg("web.gone.title"), Text: kit.Msg("web.gone.text"),
		Actions: []widgets.Action{{ID: "close", Label: kit.Msg("web.gone.close"), Variant: kit.Secondary, OnClick: close}},
	})
}
