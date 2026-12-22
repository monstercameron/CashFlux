// SPDX-License-Identifier: MIT

package reports

import (
	"context"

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
	asFlow  = "flow"
)

// chart is the time shown step by step, as a table, or as shares of what came in. Its title says
// what there is to see in it.
func (r *report) chart(ctx context.Context, page rx.Getter[reports.Page]) h.Node {
	shown := func(t *rx.Track) string {
		switch word := r.rc.Query(t, viewKey); word {
		case asTable, asFlow:
			return word
		}
		return asSteps
	}
	return widgets.Panel(ctx, widgets.PanelOpts{
		Common: kit.Common{ID: "steps"}, HeadingLevel: 2, Title: kit.Fn(func(t *rx.Track) string { return takeaway(ctx, page(t)) }),
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(
				switcher(ctx, viewKey, kit.Msg("web.reports.view"), shown, r.set, func(t *rx.Track) []kit.Option {
					return []kit.Option{
						{Value: asSteps, Label: kit.Msg("web.reports.view." + string(page(t).StepKind))},
						{Value: asTable, Label: kit.Msg("web.reports.view.table")}, {Value: asFlow, Label: kit.Msg("web.reports.view.flow")},
					}
				}),
				h.Key(shown, func(ctx context.Context, shown string) h.Node {
					switch shown {
					case asTable:
						return r.table(ctx)
					case asFlow:
						return flow(ctx, page)
					}
					return bars(ctx, kit.Msg("web.reports.chart"), []barSeries{{"in", kit.Msg("web.reports.in"), inSlot}, {"out", kit.Msg("web.reports.out"), outSlot}},
						func(t *rx.Track) []bar {
							p := page(t)
							out := make([]bar, len(p.Steps))
							for i, step := range p.Steps {
								out[i] = bar{key: step.ID, label: stepName(ctx, step, p.StepKind, p.Today), amounts: []money.Money{step.In, step.Out}}
							}
							return out
						}, r.open)
				}))
		},
	})
}

func takeaway(ctx context.Context, p reports.Page) string {
	if p.StepKind == reports.Monthly && p.Finished > 0 {
		return plural(ctx, "web.reports.chart.kept", p.Finished, i18n.Int("kept", p.KeptIn))
	}
	return i18n.T(ctx, "web.reports.chart.one", i18n.Str("in", whole(p.In.Amount)), i18n.Str("out", whole(p.Out.Amount)))
}

// open shows a record or a step in the drawer.
func (r *report) open(id string) { r.rc.SetQuery(design.OpenKey, id, router.WithScroll(false)) }

// switcher is a row of choices of which one holds. The first one leaves its word out of the address.
func switcher(ctx context.Context, key string, label kit.Text, shown rx.Getter[string], set func(key, value string), options rx.Getter[[]kit.Option]) h.Node {
	chosen := rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) { chosen.Set(shown(t)) })
	return kit.Segmented(ctx, kit.SegmentedOpts{
		Common: kit.Common{ID: key, Size: kit.SizeSm}, Label: label, Value: chosen, OptionsFn: options,
		OnChange: func(value string) {
			if value == options(rx.Untracked())[0].Value {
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
		Common: kit.Common{AriaLabel: title}, DataToggle: true, // the heading above says the same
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
	return charts.Bar(ctx, opts)
}

// flow says where a hundred went of what came in.
func flow(ctx context.Context, page rx.Getter[reports.Page]) h.Node {
	return h.Key(func(t *rx.Track) bool { return len(page(t).Shares) > 0 }, func(ctx context.Context, some bool) h.Node {
		if !some {
			return says(rx.Const([]design.Sentence{design.Say("web.reports.because.noIncome")}))
		}
		hundred := kit.Fn(func(t *rx.Track) string {
			code := page(t).Out.Amount.Currency
			return i18n.T(ctx, "web.reports.flow", i18n.Str("hundred", design.Whole(money.New(currency.MinorFromMajor(100, code), code))))
		})
		return design.Rows(ctx, design.RowsOpts{Label: hundred, Title: hundred, Plain: true, Rows: func(t *rx.Track) []design.Row {
			var rows []design.Row
			for _, share := range page(t).Shares {
				row := design.Row{ID: lineKey(share.Line), Title: lineName(ctx, share.Line, reports.ByCategory), Total: &kernel.Total{Amount: share.OfHundred}}
				if share.Line.ID != "" {
					row.Href = openAddress(share.Line.ID)
				}
				if share.Line.Kind == reports.KeptMoney {
					row.Tone = design.Good
				}
				rows = append(rows, row)
			}
			return rows
		}})
	})
}
