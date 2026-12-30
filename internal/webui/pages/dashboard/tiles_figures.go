// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"
	"net/url"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func monthName(day time.Time) string { return design.DateText(day, design.MonthName) }

func (p *home) monthTile(ctx context.Context) design.Tile {
	month := figures(p, func(tiles dashboard.Tiles) *dashboard.Month { return tiles.Month })
	return design.Tile{
		Title: kit.Fn(design.Field(p.data, func(s sheet) string {
			return i18n.T(ctx, "web.dashboard.month.title", i18n.Str("month", monthName(s.Today)))
		})),
		Link: p.leadsTo(ctx, "web.dashboard.reports", p.data.Peek().monthReport()),
		Empty: p.empty(emptyTile{
			when: func(s sheet) bool { return s.Tiles.Month != nil && quiet(s.Tiles.Month.Flow) }, text: always("web.dashboard.month.none"),
		}),
		Says: func(t *rx.Track) *design.Sentence {
			s, _ := p.data.Get(t)
			return sayMonth(month(t), s.name())
		},
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(p.rows(ctx, "web.dashboard.month.name", flowRows),
				line(ctx, func(t *rx.Track) *design.Sentence {
					s, _ := p.data.Get(t)
					return sayMover(ctx, s, month(t))
				}),
				line(ctx, func(t *rx.Track) *design.Sentence { return leftOut(ctx, month(t).Net.Missing) }))
		},
	}
}

// quiet reports that nothing came in or went out.
func quiet(flow dashboard.Flow) bool { return flow.Quiet }

func sayMonth(m dashboard.Month, member string) *design.Sentence {
	key := map[dashboard.Comparison]string{
		dashboard.Less: "web.dashboard.month.less", dashboard.More: "web.dashboard.month.more",
		dashboard.Same: "web.dashboard.month.same", dashboard.NotCompared: "web.dashboard.month.only",
	}[m.Compared]
	if member != "" {
		key += ".member"
	}
	says := design.Say(key, design.Word("member", member), design.Figure("amount", design.AmountText(m.Spending.Amount), design.Plain),
		design.Word("difference", design.AmountText(m.Difference)), design.Word("month", monthName(m.Before)))
	return &says
}

func sayMover(ctx context.Context, s sheet, m dashboard.Month) *design.Sentence {
	if m.MoverChange.IsZero() || m.Compared == dashboard.NotCompared {
		return nil
	}
	key := "web.dashboard.month.moverDown"
	if m.MoverUp {
		key = "web.dashboard.month.moverUp"
	}
	category := design.Word("category", named(ctx, m.Mover))
	if m.MoverID != "" {
		category = design.Link("category", named(ctx, m.Mover), s.address(s.monthReport()+"&open=", m.MoverID))
	}
	says := design.Say(key, category,
		design.Word("amount", design.AmountText(m.MoverChange)), design.Word("month", monthName(m.Before)))
	return &says
}

// named returns the name of a category, and words for spending without one.
func named(ctx context.Context, category string) string {
	if category == "" {
		return i18n.T(ctx, "web.dashboard.noCategory")
	}
	return category
}

func flowRows(ctx context.Context, s sheet) []design.Row {
	m := s.Tiles.Month
	if m == nil {
		return nil
	}
	kept := design.Row{ID: "kept", Title: i18n.T(ctx, "web.dashboard.month.kept"), Total: total(m.Net.Amount)}
	if m.SavedKnown {
		kept.Facts = []design.Fact{{Text: i18n.T(ctx, "web.dashboard.month.keptOf", i18n.Str("percent", design.Decimal(int64(m.SavedPercent), 0)))}}
	}
	return []design.Row{
		{ID: "in", Title: i18n.T(ctx, "web.dashboard.month.in"), Total: total(m.Income.Amount), Href: s.transactionsOf(url.Values{"flow": {"in"}})},
		{ID: "out", Title: i18n.T(ctx, "web.dashboard.month.out"), Total: total(m.Spending.Amount), Href: s.transactionsOf(url.Values{"flow": {"out"}})},
		kept,
	}
}

func (p *home) worthTile(ctx context.Context) design.Tile {
	worth := figures(p, func(tiles dashboard.Tiles) *dashboard.Worth { return tiles.Worth })
	return design.Tile{
		Title: kit.Msg("web.dashboard.worth.title"), Link: p.leadsTo(ctx, "web.dashboard.worth.why", "/networth"),
		Empty: p.empty(emptyTile{
			when: func(s sheet) bool { return !s.Setup.Account }, text: always("web.dashboard.accounts.none"),
			add: "web.dashboard.setup.account", href: addAccount,
		}),
		Says: func(t *rx.Track) *design.Sentence { return sayWorth(worth(t)) },
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(
				design.Trend(ctx, design.TrendOpts{
					Title: kit.Fn(design.Field(p.data, func(s sheet) string { return worthTime(ctx, s) })),
					Past: func(t *rx.Track) []design.DayAmount {
						points := worth(t).Points
						out := make([]design.DayAmount, len(points))
						for i, point := range points {
							out[i] = design.DayAmount{Day: point.Day, Amount: point.Amount}
						}
						return out
					},
				}),
				p.rows(ctx, "web.dashboard.worth.title", sideRows),
				line(ctx, func(t *rx.Track) *design.Sentence { return sayHousehold(ctx, worth(t)) }),
				line(ctx, func(t *rx.Track) *design.Sentence {
					without := worth(t).NoRate
					if len(without) == 0 {
						return nil
					}
					says := design.SayCount("web.dashboard.worth.without", len(without), design.Word("accounts", design.Listed(ctx, without)))
					return &says
				}))
		},
	}
}

// worthTime names the time the line covers. The line of a household with fewer records than was asked
// for begins with them.
func worthTime(ctx context.Context, s sheet) string {
	months := s.board.Options(dashboard.TileWorth).Months
	if s.Tiles.Worth != nil && len(s.Tiles.Worth.Points) > 0 {
		if first := s.Tiles.Worth.Points[0].Day; first.After(s.Today.AddDate(0, 1-months, 0)) {
			return i18n.T(ctx, "web.dashboard.worth.since", i18n.Str("day", design.Day(ctx, first, s.Today)))
		}
	}
	return i18n.T(ctx, "web.dashboard.worth.chart", design.Count("count", months))
}

func sayWorth(w dashboard.Worth) *design.Sentence {
	key := map[dashboard.Comparison]string{
		dashboard.Less: "web.dashboard.worth.down", dashboard.More: "web.dashboard.worth.up", dashboard.Same: "web.dashboard.worth.same",
		dashboard.NotCompared: "web.dashboard.worth.only",
	}[w.Compared]
	if key == "" {
		return nil
	}
	says := design.Say(key, design.Figure("amount", design.Whole(w.Net.Amount), design.Plain),
		design.Word("change", design.AmountText(w.Difference)), design.Word("month", monthName(w.Since)))
	return &says
}

func sayHousehold(ctx context.Context, w dashboard.Worth) *design.Sentence {
	if w.Household == nil {
		return nil
	}
	amount := design.Word("amount", design.Whole(w.Household.Amount))
	if len(w.Household.Missing) > 0 {
		says := design.Say("web.dashboard.worth.household.partial", amount, design.Word("currencies", design.Listed(ctx, w.Household.Missing)))
		return &says
	}
	says := design.Say("web.dashboard.worth.household", amount)
	return &says
}

func sideRows(ctx context.Context, s sheet) []design.Row {
	if s.Tiles.Worth == nil {
		return nil
	}
	return []design.Row{
		{ID: "own", Title: i18n.T(ctx, "web.dashboard.worth.own"), Total: total(s.Tiles.Worth.Own.Amount)},
		{ID: "owe", Title: i18n.T(ctx, "web.dashboard.worth.owe"), Total: total(s.Tiles.Worth.Owe.Amount)},
	}
}

func (p *home) forecastTile(ctx context.Context) design.Tile {
	forecast := figures(p, func(tiles dashboard.Tiles) *dashboard.Forecast { return tiles.Forecast })
	return design.Tile{
		Title: kit.Msg("web.dashboard.forecast.title"), Link: p.leadsTo(ctx, "web.dashboard.forecast.link", "/planning"),
		Empty: p.empty(emptyTile{
			when: func(s sheet) bool { return s.Tiles.Forecast != nil && !s.Tiles.Forecast.Known }, text: noForecast,
			add: "web.dashboard.setup.account", href: addAccount,
			noRate: func(s sheet) bool { return s.Tiles.Forecast.Accounts > 0 },
		}),
		Says: func(t *rx.Track) *design.Sentence {
			says := design.Say("web.dashboard.forecast.says", design.Figure("amount", design.Whole(forecast(t).In30.Amount), design.Plain), design.Word("count", "30"))
			return &says
		},
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(p.rows(ctx, "web.dashboard.forecast.title", forecastRows),
				line(ctx, func(t *rx.Track) *design.Sentence { return leftOut(ctx, forecast(t).In90.Missing) }))
		},
	}
}

// noForecast says why there is no forecast: no account to count, or no exchange rate for any of them.
func noForecast(s sheet) kit.Text {
	if s.Tiles.Forecast.Accounts > 0 {
		return kit.Msg("web.dashboard.forecast.noRate")
	}
	return kit.Msg("web.dashboard.answer.unknown")
}

func forecastRows(ctx context.Context, s sheet) []design.Row {
	f := s.Tiles.Forecast
	if f == nil {
		return nil
	}
	rows := []design.Row{{ID: "today", Title: i18n.T(ctx, "web.dashboard.forecast.today"), Total: total(f.Today.Amount)}}
	for _, step := range []struct {
		days  int
		total kernel.Total
	}{{30, f.In30}, {60, f.In60}, {90, f.In90}} {
		rows = append(rows, design.Row{ID: strconv.Itoa(step.days), Title: i18n.T(ctx, "web.dashboard.forecast.in", design.Count("count", step.days)), Total: total(step.total.Amount)})
	}
	return rows
}
