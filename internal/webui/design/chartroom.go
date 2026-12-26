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

// BarRoom reserves the post-ResizeObserver plot height on a charts.Bar SVG from frame 1 so phone
// tiles never jump +118 px when ResizeObserver replaces the default 640x256 viewBox.
func BarRoom(_ context.Context, small bool, chart h.Node) h.Node {
	size := "md"
	if small {
		size = "sm"
	}
	return h.Div(barRoomStyle.Sheet(), h.Data("bar-room", size), chart)
}

func chartRoomRules() []css.GlobalRule {
	return []css.GlobalRule{
		css.Global(css.LayerWhen, `[data-bar-room="md"] [data-chart="bar"] svg:not([aria-hidden="true"])`,
			css.Decls("min-block-size: min(var(--fw-chart-height-md), max(75cqw, calc(var(--fw-chart-height-md) * 0.6)))")),
		css.Global(css.LayerWhen, `[data-bar-room="sm"] [data-chart="bar"] svg:not([aria-hidden="true"])`,
			css.Decls("min-block-size: min(var(--fw-chart-height-sm), max(75cqw, calc(var(--fw-chart-height-sm) * 0.6)))")),
	}
}
