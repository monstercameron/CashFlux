// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// The keys that mean the same on every page. A page that has the thing binds them with
// PageOpts.Keys; Filters and QuickAdd do it themselves.
const (
	KeyFind     = "Ctrl+K" // opens the search over everything; the shell does that
	KeySearch   = "/"      // goes to the search of the page
	KeyAdd      = "n"
	KeyPages    = "g"       // goes to the search of the menu
	KeyJump     = "Alt+1–9" // jumps to pinned pages, or the first 9 visible pages; the shell does that
	KeyToast    = "Alt+Z"   // jumps to the newest message or Undo button; Toaster handles that
	KeyToastAlt = "F6"      // alternate shortcut for KeyToast
	KeyHelp     = "?"       // shows the keys on the Help page; the shell does that
	KeyClose    = "Esc"     // closes a drawer, a dialog or a menu; the widgets do that
)

// pickToastStop chooses the newest toast action/Undo button (kit.Button sets data-icon="true" on
// the icon-only dismiss button), falling back to the newest toast control.
func pickToastStop(said []*h.ElRef) *h.ElRef {
	for i := len(said) - 1; i >= 0; i-- {
		if said[i].Data("icon") != "true" {
			return said[i]
		}
	}
	return said[len(said)-1]
}

// Shortcut is a key and what it does.
type Shortcut struct {
	Keys string // as kit.Kbd takes them
	Does kit.Text
}

// SingleKeysEnabled reports whether single-key shortcuts are active for this browser (default true).
func SingleKeysEnabled(ctx context.Context) rx.Getter[bool] {
	if r, ok := rx.Use(ctx, runtimeKey); ok && r.singleKey != nil {
		return r.singleKey.Get
	}
	return rx.Const(true)
}

// SetSingleKeysEnabled enables or disables single-key shortcuts for this browser (WCAG 2.1.4).
func SetSingleKeysEnabled(ctx context.Context, on bool) {
	if r, ok := rx.Use(ctx, runtimeKey); ok && r.singleKey != nil {
		r.singleKey.Set(on)
	}
}

func isSingleKey(combo string) bool {
	return len([]rune(combo)) == 1
}

// SingleKeyShortcut binds a shortcut that respects the browser's single-key shortcuts preference
// (WCAG 2.1.4). Chords with modifiers (such as Ctrl+K) remain active regardless.
func SingleKeyShortcut(ctx context.Context, combo string, fn func(h.Event), opts ...h.EventOption) h.Item {
	if fn == nil {
		return nil
	}
	if !isSingleKey(combo) {
		return h.Shortcut(combo, fn, opts...)
	}
	enabled := SingleKeysEnabled(ctx)
	allOpts := append([]h.EventOption{h.AllowDefault()}, opts...)
	return h.Shortcut(combo, func(e h.Event) {
		if !enabled(rx.Untracked()) {
			return
		}
		e.PreventDefault()
		fn(e)
	}, allOpts...)
}

// Shortcuts are the keys that mean the same on every page, for Help.
func Shortcuts() []Shortcut {
	return []Shortcut{
		{KeyFind, kit.Msg("web.key.find")},
		{KeySearch, kit.Msg("web.key.search")},
		{KeyAdd, kit.Msg("web.key.add")},
		{KeyPages, kit.Msg("web.key.pages")},
		{KeyJump, kit.Msg("web.key.jump")},
		{KeyToast, kit.Msg("web.key.message")},
		{KeyHelp, kit.Msg("web.key.help")},
		{KeyClose, kit.Msg("web.key.close")},
	}
}
