// SPDX-License-Identifier: MIT

package budgets

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

const maxRecentPoolDraws = 3

// overflowPool shows the household's shared overflow pool whenever any pool budget or draw exists.
func (p *plan) overflowPool(ctx context.Context, page rx.Getter[budgets.Page]) h.Node {
	has := func(t *rx.Track) bool { return page(t).OverflowPool != nil }
	return h.If(has, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{
			Label: kit.Msg("web.budgets.pool.title"),
			Title: kit.Msg("web.budgets.pool.title"),
			Rows:  func(t *rx.Track) []design.Row { return p.poolRows(ctx, page(t)) },
		})
	})
}

func (p *plan) poolRows(ctx context.Context, page budgets.Page) []design.Row {
	pool := page.OverflowPool
	if pool == nil {
		return nil
	}
	multi := len(pool.Currencies) > 1
	rows := make([]design.Row, 0, len(pool.Currencies)+1+min(len(pool.RecentDraws), maxRecentPoolDraws))
	for _, cur := range pool.Currencies {
		rows = append(rows, poolCurrencyRow(ctx, page, cur, multi))
	}
	if len(pool.Contributors) > 0 {
		names := make([]string, len(pool.Contributors))
		for i, c := range pool.Contributors {
			names[i] = c.Name
		}
		rows = append(rows, design.Row{
			ID:     "pool-contributors",
			Title:  i18n.T(ctx, "web.budgets.pool.contributors"),
			Detail: design.Listed(ctx, names),
		})
	}
	for i, d := range pool.RecentDraws {
		if i >= maxRecentPoolDraws {
			break
		}
		rows = append(rows, design.Row{
			ID:     "pool-draw-" + d.ID,
			Title:  i18n.T(ctx, "web.budgets.pool.drawTitle", design.Named("budget", d.BudgetName)),
			Detail: design.Day(ctx, d.At, page.Today),
			Total:  &kernel.Total{Amount: d.Amount},
			Href:   panel{verb: openVerb, id: d.BudgetID}.href(),
		})
	}
	return rows
}

func poolCurrencyRow(ctx context.Context, page budgets.Page, c budgets.OverflowPoolCurrency, multi bool) design.Row {
	curArg := i18n.Str("currency", c.Currency)
	row := design.Row{ID: "pool-" + c.Currency}
	switch {
	case c.Shortfall.IsPositive():
		if multi {
			row.Title = i18n.T(ctx, "web.budgets.pool.titleCurrency", curArg)
		} else {
			row.Title = i18n.T(ctx, "web.budgets.pool.title")
		}
		row.Reading = i18n.T(ctx, "web.budgets.pool.short", i18n.Str("amount", design.AmountText(c.Shortfall)))
		row.Tone = design.Bad
		row.Detail = i18n.T(ctx, "web.budgets.pool.shortDetail",
			i18n.Str("drawn", design.AmountText(c.Drawn)),
			i18n.Str("contributed", design.AmountText(c.Contributed)))
	case len(c.Missing) > 0:
		row.Title = i18n.T(ctx, "web.budgets.pool.titleCurrency", curArg)
		row.Reading = i18n.T(ctx, "web.budgets.pool.rateReading")
		row.Tone = design.Watch
		row.Detail = i18n.T(ctx, "web.budgets.pool.rateDetail", i18n.Str("currencies", design.Listed(ctx, c.Missing)))
	default:
		if multi {
			row.Title = i18n.T(ctx, "web.budgets.pool.availableCurrency", curArg)
		} else {
			row.Title = i18n.T(ctx, "web.budgets.pool.available")
		}
		row.Total = &kernel.Total{Amount: c.Available}
		if c.Contributed.IsPositive() || c.Drawn.IsPositive() {
			row.Detail = i18n.T(ctx, "web.budgets.pool.balanceDetail",
				i18n.Str("contributed", design.AmountText(c.Contributed)),
				i18n.Str("drawn", design.AmountText(c.Drawn)))
		} else {
			row.Detail = i18n.T(ctx, "web.budgets.pool.emptyDetail")
		}
		if page.CanEdit && c.Available.IsPositive() && hasOverInCurrency(page, c.Currency) {
			row.Actions = []widgets.Action{{
				ID:      "cover-over-" + c.Currency,
				Label:   kit.Msg("web.budgets.pool.coverOver"),
				Variant: kit.Secondary,
				Href:    panel{verb: coverVerb, id: everyID, from: fromPool}.href(),
			}}
		}
	}
	return row
}

func hasOverInCurrency(page budgets.Page, cur string) bool {
	for _, line := range page.Budgets {
		if !line.Saving && !line.TrackingOnly &&
			(line.Standing == budgets.OverLimit || line.Standing == budgets.ShortForBills) &&
			line.Limit.Currency == cur {
			return true
		}
	}
	return false
}
