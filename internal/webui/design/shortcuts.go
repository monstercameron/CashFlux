// SPDX-License-Identifier: MIT

package design

import "github.com/monstercameron/GoWebFrameWidgets/kit"

// The keys that mean the same on every page. A page that has the thing binds them with
// PageOpts.Keys; Filters and QuickAdd do it themselves.
const (
	KeySearch = "/"
	KeyAdd    = "n"
	KeyPages  = "g"   // goes to the search of the menu
	KeyHelp   = "?"   // shows the keys on the Help page; the shell does that
	KeyClose  = "Esc" // closes a drawer, a dialog or a menu; the widgets do that
)

// Shortcut is a key and what it does.
type Shortcut struct {
	Keys string // as kit.Kbd takes them
	Does kit.Text
}

// Shortcuts are the keys that mean the same on every page, for Help.
func Shortcuts() []Shortcut {
	return []Shortcut{
		{KeySearch, kit.Msg("web.key.search")},
		{KeyAdd, kit.Msg("web.key.add")},
		{KeyPages, kit.Msg("web.key.pages")},
		{KeyHelp, kit.Msg("web.key.help")},
		{KeyClose, kit.Msg("web.key.close")},
	}
}
