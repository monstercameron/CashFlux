// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"
	"net/url"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/charts"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func (p *home) breakdownTile(ctx context.Context) tile {
	breakdown := figures(p, func(tiles dashboard.Tiles) *dashboard.Breakdown { return tiles.Breakdown })
	return tile{
		Title: kit.Msg("web.dashboard.breakdown.title"), Link: p.leadsTo("web.dashboard.reports", "/reports"),
		Empty: p.empty(emptyTile{
			when: func(s sheet) bool { return s.Tiles.Breakdown != nil && len(s.Tiles.Breakdown.Slices) == 0 }, text: always("web.dashboard.breakdown.none"),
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
			}), line(ctx, func(t *rx.Track) *design.Sentence { return leftOut(breakdown(t).Total.Missing) }))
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
		p.rc.Navigate(s.transactionsOf(url.Values{"flow": {"out"}, "category": parts[i].CategoryIDs}))
	}
}
