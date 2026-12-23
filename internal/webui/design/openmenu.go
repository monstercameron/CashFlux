// SPDX-License-Identifier: MIT

package design

import (
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// layered marks an element that keeps what is in it together: nothing in it can lie above what comes after
// it. A list and a board do so because they are measured, the place of a menu and a tile because they lie
// above a link.
func layered() h.Item { return h.Data("layer", "") }

// menuRules lift every layer around an open menu, so that the menu lies above the rows and tiles that
// come later, and above the rows below its own row. While no menu is open they stay as they are: the
// header and messages lie above all of them.
func menuRules() []css.GlobalRule {
	const open = `[aria-haspopup="menu"][aria-expanded="true"]`
	return []css.GlobalRule{
		css.Global(css.LayerWhen, "[data-layer]:has("+open+")", css.Decls("position: relative; z-index: 3")),
		// The menu of pages keeps its place, or it would scroll away.
		css.Global(css.LayerWhen, "[data-rail]:has("+open+")", css.Decls("z-index: 3")),
		// The menu keeps clear of the edge of the window, and does not know of the bar there, nor of the dock above it:
		// monstercameron/GoWebFrameWidgets#306.
		css.GlobalMedia(css.LayerWhen, ds.BelowMD, ":root:has([data-layer] "+open+`) :is([data-bottom-bar], [data-dock][data-pinned="true"])`, css.Decls("visibility: hidden")),
	}
}
