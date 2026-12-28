// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

var barRoomStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("container-type: inline-size; min-width: 0"))
}}

// BarRoom gives the drawing of a charts.Bar the height from its first frame that it has once it knows its
// width. Until then it is a picture of 640 by 256, too low on a phone and too high in a wide tile, and what
// stands below would move.
func BarRoom(_ context.Context, small bool, chart h.Node) h.Node {
	size := "md"
	if small {
		size = "sm"
	}
	return h.Div(barRoomStyle.Sheet(), h.Data("bar-room", size), chart)
}

func chartRoomRules() []css.GlobalRule {
	return []css.GlobalRule{
		css.Global(css.LayerWhen, `[data-bar-room="md"] [data-chart="bar"] [id$="-plot"] > svg`,
			css.Decls("min-block-size: min(var(--fw-chart-height-md), max(75cqw, calc(var(--fw-chart-height-md) * 0.6))); max-block-size: var(--fw-chart-height-md)")),
		css.Global(css.LayerWhen, `[data-bar-room="sm"] [data-chart="bar"] [id$="-plot"] > svg`,
			css.Decls("min-block-size: min(var(--fw-chart-height-sm), max(75cqw, calc(var(--fw-chart-height-sm) * 0.6))); max-block-size: var(--fw-chart-height-sm)")),
	}
}
