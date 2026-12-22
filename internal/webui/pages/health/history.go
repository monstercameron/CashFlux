// SPDX-License-Identifier: MIT

package health

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/charts"
	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// history is the score month by month. Each month is judged by itself, so it is a bar.
func history(ctx context.Context, page rx.Getter[health.Page]) h.Node {
	return widgets.Panel(ctx, widgets.PanelOpts{Common: kit.Common{ID: "time"}, Title: kit.Msg("web.health.time"), HeadingLevel: 2, Body: func(ctx context.Context) h.Node {
		return h.Fragment(
			h.P(ds.Prose, h.Text(func(t *rx.Track) string { return changed(ctx, page(t).Change) })),
			h.If(func(t *rx.Track) bool { return len(page(t).History) > 0 }, func(ctx context.Context) h.Node {
				return charts.Bar(ctx, charts.BarOpts{
					Common: kit.Common{AriaLabel: kit.Msg("web.health.time.chart")},
					Labels: func(t *rx.Track) []kit.Text { return months(page(t).History) },
					Series: func(t *rx.Track) []charts.Values {
						return []charts.Values{{Key: "score", Name: kit.Msg("web.health.time.score"), Slot: 1, Values: scores(page(t).History)}}
					},
					Domain: charts.Domain{Min: 0, Max: 100}, ShowValues: true, DataToggle: true,
					FormatValue: func(points float64) string { return strconv.FormatFloat(points, 'f', 0, 64) },
				})
			}),
		)
	}})
}

func changed(ctx context.Context, c health.Change) string {
	switch c.Way {
	case health.NotCompared:
		return kit.Msg("web.health.time.none").Resolve(ctx)
	case health.Same:
		return kit.Msg("web.health.time.same").Resolve(ctx)
	}
	return plural(ctx, "web.health.time."+string(c.Way), c.Points)
}

// months names the readings. The last one is today and not the end of a month.
func months(list []health.Reading) []kit.Text {
	out := make([]kit.Text, len(list))
	for i, r := range list {
		out[i] = kit.Lit(design.ShortMonth(r.Day))
	}
	if len(out) > 0 {
		out[len(out)-1] = kit.Msg("web.health.time.now")
	}
	return out
}

func scores(list []health.Reading) []float64 {
	out := make([]float64, len(list))
	for i, r := range list {
		out[i] = float64(r.Points)
	}
	return out
}
