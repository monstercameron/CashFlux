// SPDX-License-Identifier: MIT

package dashboard

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/charts"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func (p *home) breakdownTile(ctx context.Context) design.Tile {
	breakdown := figures(p, func(tiles dashboard.Tiles) *dashboard.Breakdown { return tiles.Breakdown })
	return design.Tile{
		Title: kit.Msg("web.dashboard.breakdown.title"), Link: p.leadsTo(ctx, "web.dashboard.reports", p.data.Peek().monthReport()),
		Empty: p.empty(emptyTile{
			when: func(s sheet) bool { return s.Tiles.Breakdown != nil && len(s.Tiles.Breakdown.Slices) == 0 }, text: func(s sheet) kit.Text {
				if missing := s.Tiles.Breakdown.Total.Missing; len(missing) > 0 {
					return kit.Msg("web.dashboard.breakdown.unknown", i18n.Str("currencies", joined(ctx, missing)))
				}
				return kit.Msg("web.dashboard.breakdown.none")
			},
		}),
		Says: design.Field(p.data, func(s sheet) *design.Sentence {
			if s.Tiles.Breakdown == nil || len(s.Tiles.Breakdown.Slices) == 0 {
				return nil
			}
			first := s.Tiles.Breakdown.Slices[0]
			says := design.Say("web.dashboard.breakdown.says", design.Word("category", named(ctx, first.Name)),
				design.Figure("percent", i18n.T(ctx, "web.dashboard.percent", i18n.Int("percent", first.Percent)), design.Plain),
				design.Word("month", monthName(s.Today)))
			return &says
		}),
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(charts.ShareBar(ctx, charts.ShareBarOpts{
				Common: kit.Common{AriaLabel: kit.Msg("web.dashboard.breakdown.title")}, OnPick: p.showSlice,
				Shares: func(t *rx.Track) []charts.Share { return shares(ctx, breakdown(t)) },
			}), line(ctx, func(t *rx.Track) *design.Sentence { return leftOut(ctx, breakdown(t).Total.Missing) }))
		},
	}
}

func shares(ctx context.Context, b dashboard.Breakdown) []charts.Share {
	out := make([]charts.Share, len(b.Slices))
	for i, slice := range b.Slices {
		name := named(ctx, slice.Name)
		if slice.Rest {
			name = i18n.T(ctx, "web.dashboard.breakdown.other")
		}
		out[i] = charts.Share{ID: sliceID(slice), Label: kit.Lit(name), Value: float64(slice.Percent), Text: kit.Lit(design.AmountText(slice.Amount))}
	}
	return out
}

func sliceID(slice dashboard.Slice) string {
	if slice.Rest {
		return "rest"
	}
	return "category " + strings.Join(slice.CategoryIDs, " ")
}

// showSlice opens the transactions behind a part of the spending.
func (p *home) showSlice(id string) {
	s := p.data.Peek()
	if s.Tiles.Breakdown == nil {
		return
	}
	parts := s.Tiles.Breakdown.Slices
	if i := slices.IndexFunc(parts, func(slice dashboard.Slice) bool { return sliceID(slice) == id }); i >= 0 {
		p.rc.Navigate(s.transactionsOf(url.Values{"flow": {"out"}, "category": {categoriesOf(parts[i])}}))
	}
}

// categoriesOf writes the categories of a part as the filter of Transactions reads and names them:
// all in one word, with a word of its own for what has no category.
func categoriesOf(slice dashboard.Slice) string {
	ids := make([]string, len(slice.CategoryIDs))
	for i, id := range slice.CategoryIDs {
		ids[i] = cmp.Or(id, transactions.None)
	}
	return strings.Join(ids, ",")
}

func (p *home) cashFlowTile(ctx context.Context) design.Tile {
	flow := figures(p, func(tiles dashboard.Tiles) *dashboard.CashFlow { return tiles.CashFlow })
	return design.Tile{
		Title: kit.Msg("web.dashboard.cashflow.title"), Link: p.leadsTo(ctx, "web.dashboard.reports", "/reports"),
		Empty: p.empty(emptyTile{
			when: func(s sheet) bool {
				return s.Tiles.CashFlow != nil && !slices.ContainsFunc(s.Tiles.CashFlow.Months, busy)
			}, text: always("web.dashboard.month.none"),
		}),
		Says: func(t *rx.Track) *design.Sentence { return sayCashFlow(flow(t)) },
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(cashFlowChart(ctx, flow), line(ctx, func(t *rx.Track) *design.Sentence {
				var missing []string
				for _, month := range flow(t).Months {
					missing = append(missing, month.Net.Missing...)
				}
				slices.Sort(missing)
				return leftOut(ctx, slices.Compact(missing))
			}))
		},
	}
}

func busy(flow dashboard.Flow) bool { return !quiet(flow) }

func sayCashFlow(flow dashboard.CashFlow) *design.Sentence {
	key := map[dashboard.Comparison]string{
		dashboard.More: "web.dashboard.cashflow.kept", dashboard.Less: "web.dashboard.cashflow.over", dashboard.Same: "web.dashboard.cashflow.even",
	}[flow.Compared]
	if key == "" {
		return nil
	}
	says := design.Say(key, design.Figure("amount", design.AmountText(flow.Difference), design.Plain),
		design.Word("month", monthName(flow.Months[len(flow.Months)-1].Start)))
	return &says
}

func cashFlowChart(ctx context.Context, flow rx.Getter[dashboard.CashFlow]) h.Node {
	return design.BarRoom(ctx, false, charts.Bar(ctx, charts.BarOpts{
		Title: kit.Msg("web.dashboard.cashflow.chart"), DataToggle: true,
		Labels: func(t *rx.Track) []kit.Text {
			var out []kit.Text
			for _, month := range flow(t).Months {
				out = append(out, kit.Lit(design.DateText(month.Start, design.MonthShort)))
			}
			return out
		},
		Series: func(t *rx.Track) []charts.Values {
			// Money in is green and money out in ink, as everywhere.
			in := charts.Values{Key: "in", Name: kit.Msg("web.dashboard.cashflow.in"), Slot: 1}
			out := charts.Values{Key: "out", Name: kit.Msg("web.dashboard.cashflow.out"), Slot: 8}
			for _, month := range flow(t).Months {
				in.Values = append(in.Values, design.PlotValue(month.Income.Amount))
				out.Values = append(out.Values, design.PlotValue(month.Spending.Amount))
			}
			return []charts.Values{in, out}
		},
		FormatValue: func(value float64) string {
			months := flow(rx.Untracked()).Months
			if len(months) == 0 {
				return ""
			}
			code := months[0].Net.Amount.Currency
			return design.AmountText(money.New(currency.MinorFromMajor(value, code), code))
		},
	}))
}
