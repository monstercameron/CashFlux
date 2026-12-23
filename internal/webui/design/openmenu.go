// SPDX-License-Identifier: MIT

package design

import (
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
)

// layered marks an element that keeps what is in it together: nothing in it can lie above what comes after
// it. A list and a board do so because they are measured, the place of a menu and a tile because they lie
// above a link.
func layered() h.Item { return h.Data("layer", "") }

// menuRules lift every layer around an open menu, so that the menu lies above the rows and tiles that
// come later, and above the rows below its own row. While no menu is open they stay as they are: the
// header and messages lie above all of them.
func menuRules() []css.GlobalRule {
	return []css.GlobalRule{
		css.Global(css.LayerWhen, `[data-layer]:has([aria-haspopup="menu"][aria-expanded="true"])`, css.Decls("position: relative; z-index: 3")),
	}
}
