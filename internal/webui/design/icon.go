// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// Icon is a drawn symbol GoWebFrameWidgets does not have. Prefer widgets.Icon.
type Icon string

// The icons of the bottom bar and the head, as paths on a 24 by 24 grid.
const (
	IconHome         Icon = "M4 11 12 4l8 7M6 9.5V20h12V9.5"
	IconTransactions Icon = "M4 7h13M14 4l3 3-3 3M20 17H7M10 14l-3 3 3 3"
	IconAdd          Icon = "M12 5v14M5 12h14"
	IconBudgets      Icon = "M4 20V10M10 20V4M16 20v-7M22 20H2"
	IconMore         Icon = "M4 7h16M4 12h16M4 17h16"
	IconBell         Icon = "M6 16V11a6 6 0 0 1 12 0v5l2 2H4zM10 21h4"

	// IconChevron points at what is folded. It is turned when that opens.
	IconChevron Icon = "m9 5 7 7-7 7"
	// IconBack leads to the list this came from.
	IconBack Icon = "m15 5-7 7 7 7"
	// IconUp and IconDown move something by one place.
	IconUp   Icon = "M12 19V5M6 11l6-6 6 6"
	IconDown Icon = "M12 5v14M6 13l6 6 6-6"
	// IconWarning marks what needs a decision.
	IconWarning Icon = "M12 4 2.5 20h19zM12 10v4.5M12 17.2v.1"
	// IconClose ends something that is under way.
	IconClose Icon = "m6 6 12 12M18 6 6 18"
	// IconDots opens the menu of one record.
	IconDots Icon = "M6 12a1 1 0 1 1-2 0 1 1 0 0 1 2 0M13 12a1 1 0 1 1-2 0 1 1 0 0 1 2 0M20 12a1 1 0 1 1-2 0 1 1 0 0 1 2 0"
)

var iconStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("width: 1.25em; height: 1.25em; flex: none; fill: none; stroke: currentColor; stroke-width: 1.75; stroke-linecap: round; stroke-linejoin: round"))
}}

// Draw returns the icon at the size of the text around it. The control it belongs to names it.
func (i Icon) Draw(context.Context) h.Node {
	return h.Svg(iconStyle.Sheet(), h.Attr("viewBox", "0 0 24 24"), h.Aria("hidden", "true"), h.Attr("focusable", "false"),
		h.Path(h.Attr("d", string(i))))
}
