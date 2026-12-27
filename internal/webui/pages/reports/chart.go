// SPDX-License-Identifier: MIT

package reports

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/charts"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The ways to look at the time shown. The chart is the usual one and not in the address.
const (
	asSteps = "steps"
	asTable = "table"
)

// chart is the time shown step by step, or as a table. Its title says what there is to see in it.
func (r *report) chart(ctx context.Context, page rx.Getter[reports.Page]) h.Node {
	shown := func(t *rx.Track) string {
		if r.rc.Query(t, viewKey) == asTable {
			return asTable
		}
		return asSteps
	}
	return design.Panel(ctx, widgets.PanelOpts{
		Common: kit.Common{ID: "steps"}, HeadingLevel: 2, Title: kit.Fn(func(t *rx.Track) string { return takeaway(ctx, page(t)) }),
		Subtitle: kit.Fn(func(t *rx.Track) string { return overall(ctx, page(t)) }),
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(
				switcher(ctx, viewKey, kit.Msg("web.reports.view"), shown, r.set, []kit.Option{
					{Value: asSteps, Label: kit.Fn(func(t *rx.Track) string { return i18n.T(ctx, "web.reports.view."+string(page(t).StepKind)) })},
					{Value: asTable, Label: kit.Msg("web.reports.view.table")},
				}),
				h.Key(shown, func(ctx context.Context, shown string) h.Node {
					if shown == asTable {
						return r.table(ctx)
					}
					return bars(ctx, kit.Msg("web.reports.chart"), []barSeries{{"in", kit.Msg("web.reports.in"), inSlot}, {"out", kit.Msg("web.reports.out"), outSlot}},
						func(t *rx.Track) []bar {
							p := page(t)
							out := make([]bar, len(p.Steps))
							for i, step := range p.Steps {
								out[i] = bar{key: step.ID, label: barName(ctx, p, i), amounts: []money.Money{step.In, step.Out}}
							}
							return out
						}, r.open)
				}))
		},
	})
}

// barName is a step below the chart. The first month and each January say of which year they are.
func barName(ctx context.Context, p reports.Page, at int) string {
	step := p.Steps[at]
	if p.StepKind == reports.Monthly && !step.Running && (at == 0 || step.From.Month() == time.January) {
		return design.Month(step.From)
	}
	return stepName(ctx, step, p.StepKind, p.Today)
}

// overall says what the months come to, and that the last one is in it as far as it goes.
func overall(ctx context.Context, p reports.Page) string {
	if p.StepKind != reports.Monthly || p.Finished == 0 {
		return ""
	}
	key, amount := "web.reports.chart.all", p.Kept
	if amount.IsNegative() {
		key, amount = "web.reports.chart.over", negOrSame(amount)
	}
	last := p.Steps[len(p.Steps)-1]
	if last.Running {
		key += ".soFar"
	}
	text := i18n.T(ctx, key, i18n.Str("amount", whole(amount)), i18n.Str("name", monthName(last.From, p.Today)))
	if codes := mergeMissing(p.In.Missing, p.Out.Missing); len(codes) > 0 {
		return i18n.T(ctx, "web.reports.inAll.missing", i18n.Str("total", text), i18n.Str("missing", missing(ctx, kernel.Total{Missing: codes})))
	}
	return text
}

func takeaway(ctx context.Context, p reports.Page) string {
	if p.StepKind == reports.Monthly && p.Finished > 0 {
		return plural(ctx, "web.reports.chart.kept", p.Finished, design.Count("kept", p.KeptIn))
	}
	text := i18n.T(ctx, "web.reports.chart.one", i18n.Str("in", whole(p.In.Amount)), i18n.Str("out", whole(p.Out.Amount)))
	if codes := mergeMissing(p.In.Missing, p.Out.Missing); len(codes) > 0 {
		return i18n.T(ctx, "web.reports.inAll.missing", i18n.Str("total", text), i18n.Str("missing", missing(ctx, kernel.Total{Missing: codes})))
	}
	return text
}

// open shows a record or a step in the drawer.
func (r *report) open(id string) { r.rc.SetQuery(design.OpenKey, id, router.WithScroll(false)) }

// switcher is a row of choices of which one holds. The first one leaves its word out of the address.
// Passing fixed Options (with reactive labels when needed) prevents Segmented from rebuilding its
// buttons and dropping keyboard focus.
func switcher(ctx context.Context, key string, label kit.Text, shown rx.Getter[string], set func(key, value string), options []kit.Option) h.Node {
	chosen := rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) { chosen.Set(shown(t)) })
	first := ""
	if len(options) > 0 {
		first = options[0].Value
	}
	return design.Segmented(ctx, kit.SegmentedOpts{
		Common: kit.Common{ID: key, Size: kit.SizeSm}, Label: label, Value: chosen, Options: options,
		OnChange: func(value string) {
			if value == first {
				value = ""
			}
			set(key, value)
		},
	})
}

// Money coming in is green and money going out in ink, as everywhere.
const (
	inSlot  = 1
	outSlot = 8
)

type barSeries struct {
	key  string
	name kit.Text
	slot int
}

// bar is a place in a chart with its amounts, one for each series.
type bar struct {
	key, label string
	amounts    []money.Money
}

// bars draws amounts side by side. A press on one opens it by its key, unless open is nil.
func bars(ctx context.Context, title kit.Text, series []barSeries, data rx.Getter[[]bar], open func(key string)) h.Node {
	opts := charts.BarOpts{
		Common: kit.Common{AriaLabel: title}, DataToggle: open == nil, // the other chart has the table beside it, and the heading above says the same
		Labels: func(t *rx.Track) []kit.Text {
			var labels []kit.Text
			for _, bar := range data(t) {
				labels = append(labels, kit.Lit(bar.label))
			}
			return labels
		},
		Keys: func(t *rx.Track) []string {
			var keys []string
			for _, bar := range data(t) {
				keys = append(keys, bar.key)
			}
			return keys
		},
		Series: func(t *rx.Track) []charts.Values {
			out := make([]charts.Values, len(series))
			for i, s := range series {
				out[i] = charts.Values{Key: s.key, Name: s.name, Slot: s.slot}
				for _, bar := range data(t) {
					out[i].Values = append(out[i].Values, design.PlotValue(bar.amounts[i]))
				}
			}
			return out
		},
		FormatValue: func(value float64) string {
			all := data(rx.Untracked())
			if len(all) == 0 {
				return ""
			}
			code := all[0].amounts[0].Currency
			return whole(money.New(currency.MinorFromMajor(value, code), code))
		},
	}
	if open != nil {
		opts.OnActivate = func(at charts.Active) { open(at.Key) }
	}
	return design.BarRoom(ctx, false, charts.Bar(ctx, opts))
}
