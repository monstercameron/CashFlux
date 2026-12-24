// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"fmt"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// The line is drawn on a sheet of this size and stretched over its place. It keeps a little away
// from the upper and the lower edge, where half of its stroke would be cut off.
const (
	courseWidth  = 100.0
	courseHeight = 24.0
	courseMargin = 2.0
)

// The line stands below the amount where the list is narrow, and before it where that is wide. In a slim
// list it goes below the facts, into the place of the meter that such a row does not have.
var courseStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("grid-column: 4; grid-row: calc(2 + var(--moved, 0)); justify-self: end; align-self: start; width: 4rem; height: var(--fw-space-md); fill: none; stroke: var(--fw-muted); stroke-width: var(--fw-border-width-strong); stroke-linecap: round; stroke-linejoin: round"),
		css.Container(slimList, css.Decls("grid-column: 2 / -1; grid-row: 4; justify-self: start")),
		css.Container(wideList, css.Decls("grid-column: 3; grid-row: 1 / 3; align-self: center; width: 5rem; height: var(--fw-space-lg); margin-inline-start: var(--fw-space-lg)")))
}}

// hasCourse reports that a row shows its course. The place belongs to a meter or to shares first.
func (r Row) hasCourse() bool { return len(r.Course) > 1 && r.Meter == nil && len(r.Shares) == 0 }

// courseLine draws the course of a row. It is only a hint: the drawer of the record has the line
// with its words and its table. So it is not the Sparkline of Widgets, which can be read with the
// keyboard and would put a stop and a table into every row.
func courseLine(item rx.Read[Row]) h.Node {
	return h.Key(func(t *rx.Track) string { return coursePath(item.Get(t).Course) }, func(_ context.Context, path string) h.Node {
		return h.Svg(courseStyle.Sheet(), h.Data("course", ""), h.Attr("viewBox", fmt.Sprintf("0 0 %g %g", courseWidth, courseHeight)),
			h.Attr("preserveAspectRatio", "none"), h.Aria("hidden", "true"), h.Attr("focusable", "false"),
			h.Path(h.Attr("d", path), h.Attr("vector-effect", "non-scaling-stroke")))
	})
}

// coursePath leads through the days, each at its place in time, from the least to the most of the
// row. When nothing changes the line runs through the middle.
func coursePath(days []DayAmount) string {
	if len(days) < 2 {
		return ""
	}
	least, most := PlotValue(days[0].Amount), PlotValue(days[0].Amount)
	for _, day := range days {
		least, most = min(least, PlotValue(day.Amount)), max(most, PlotValue(day.Amount))
	}
	first := days[0].Day
	span := days[len(days)-1].Day.Sub(first)
	var path strings.Builder
	for i, day := range days {
		x, y := 0.0, courseHeight/2
		if span > 0 {
			x = courseWidth * day.Day.Sub(first).Hours() / span.Hours()
		}
		if most > least {
			y = courseMargin + (courseHeight-2*courseMargin)*(most-PlotValue(day.Amount))/(most-least)
		}
		pen := "L"
		if i == 0 {
			pen = "M"
		}
		fmt.Fprintf(&path, "%s%.1f %.1f", pen, x, y)
	}
	return path.String()
}
