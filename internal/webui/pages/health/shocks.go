// SPDX-License-Identifier: MIT

package health

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// shocks says what would happen if something went wrong, each in its standard size.
func shocks(ctx context.Context, page rx.Getter[health.Page]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Title: kit.Msg("web.health.if"), Label: kit.Msg("web.health.if"), Rows: func(t *rx.Track) []design.Row {
		var rows []design.Row
		for _, s := range page(t).Shocks {
			o := s.Sizes[s.Standard]
			rows = append(rows, design.Row{ID: string(s.Kind), Title: sizeText(ctx, s.Kind, o), Detail: outcome(ctx, "web.health.if.", o)})
		}
		return rows
	}})
}

// sizeText names a shock in one of its sizes: "20% less income".
func sizeText(ctx context.Context, kind health.ShockKind, o health.Outcome) string {
	switch kind {
	case health.Bill:
		return i18n.T(ctx, "web.health.bill", i18n.Str("bill", whole(o.Bill)))
	case health.Rates:
		return plural(ctx, "web.health.rates", o.Percent)
	}
	return i18n.T(ctx, "web.health.pay", i18n.Int("percent", o.Percent))
}

// outcome says what one size would do, in the wording that starts with prefix.
func outcome(ctx context.Context, prefix string, o health.Outcome) string {
	args := []i18n.Arg{
		i18n.Int("percent", o.Percent), i18n.Int("count", o.Percent), i18n.Str("bill", whole(o.Bill)),
		i18n.Str("amount", whole(o.Amount)), i18n.Str("months", design.Months(ctx, o.Tenths)), i18n.Str("year", whole(o.Year)),
	}
	if o.Case == health.CostsMore {
		args[3], args[5] = i18n.Str("amount", design.AmountText(o.Amount)), i18n.Str("year", design.AmountText(o.Year))
	}
	return i18n.T(ctx, prefix+string(o.Case), args...)
}
