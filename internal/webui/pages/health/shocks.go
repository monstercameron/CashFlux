// SPDX-License-Identifier: MIT

package health

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// shocks says what would happen if something went wrong, each in its standard size.
func shocks(ctx context.Context, page rx.Getter[health.Page]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Title: kit.Msg("web.health.if"), Label: kit.Msg("web.health.if"), Rows: func(t *rx.Track) []design.Row {
		var rows []design.Row
		for _, s := range page(t).Shocks {
			o := s.Sizes[s.Standard]
			row := design.Row{ID: string(s.Kind), Title: sizeText(ctx, s.Kind, o), Detail: outcome(ctx, "web.health.if.", o), Href: openAddress(string(s.Kind))}
			if len(s.Missing) > 0 {
				row.Note = without(ctx, s.Missing).String(ctx)
			}
			rows = append(rows, row)
		}
		return rows
	}})
}

// sizeText names a shock in one of its sizes: "20% less income".
func sizeText(ctx context.Context, kind health.ShockKind, o health.Outcome) string {
	switch kind {
	case health.Bill:
		return i18n.T(ctx, "web.health.bill", design.Named("bill", whole(o.Bill)))
	case health.Rates:
		return design.Plural(ctx, "web.health.rates", o.Percent)
	}
	return i18n.T(ctx, "web.health.pay", i18n.Int("percent", o.Percent))
}

// outcome says what one size would do, in the wording that starts with prefix.
func outcome(ctx context.Context, prefix string, o health.Outcome) string {
	args := []i18n.Arg{
		i18n.Int("percent", o.Percent), design.Count("count", o.Percent), design.Named("bill", whole(o.Bill)),
		i18n.Str("amount", whole(o.Amount)), i18n.Str("months", design.Months(ctx, o.Tenths)), i18n.Str("year", whole(o.Year)),
	}
	if o.Case == health.CostsMore {
		args[3], args[5] = i18n.Str("amount", design.AmountText(o.Amount)), i18n.Str("year", design.AmountText(o.Year))
	}
	return i18n.T(ctx, prefix+string(o.Case), args...)
}

// shock compares all sizes of one shock.
func shock(ctx context.Context, page rx.Getter[health.Page], kind health.ShockKind, close func()) h.Node {
	now := func(t *rx.Track) health.Shock { s, _ := shockOf(page(t), kind); return s }
	return design.Record(ctx, design.RecordOpts{
		Answer: func(t *rx.Track) []design.Sentence {
			s := now(t)
			if len(s.Sizes) == 0 {
				return nil
			}
			out := shockAnswer(ctx, s.Sizes[s.Standard])
			if len(s.Missing) > 0 {
				out = append(out, without(ctx, s.Missing))
			}
			return out
		},
		Sections: []design.Section{
			{Title: kit.Msg("web.health.if.sizes"), Body: func(context.Context) h.Node {
				return lines(func(t *rx.Track) []line {
					var out []line
					for _, o := range now(t).Sizes {
						out = append(out, line{sizeText(ctx, kind, o), outcome(ctx, "web.health.if.short.", o)})
					}
					return out
				})
			}},
			{Title: kit.Msg("web.health.if.rests"), Body: func(context.Context) h.Node {
				return lines(func(t *rx.Track) []line { return basis(ctx, kind, page(t).Basis) })
			}},
		},
	})
}

func shockAnswer(ctx context.Context, o health.Outcome) []design.Sentence {
	amount := whole(o.Amount)
	if o.Case == health.CostsMore {
		amount = design.AmountText(o.Amount)
	}
	says := design.Say("web.health.if.says."+string(o.Case), design.Word("percent", strconv.Itoa(o.Percent)), design.Word("bill", whole(o.Bill)),
		design.Figure("amount", amount, design.Plain), design.Figure("months", design.Months(ctx, o.Tenths), design.Plain))
	says.Count, says.Plural = o.Percent, o.Case == health.CostsMore
	out := []design.Sentence{says}
	if o.Interest != nil {
		out = append(out, design.Say("web.health.if.says.interest", design.Word("interest", design.AmountText(*o.Interest))))
	}
	return out
}

func basis(ctx context.Context, kind health.ShockKind, b health.Basis) []line {
	row := func(key string, amount money.Money) line {
		return line{i18n.T(ctx, "web.health.if."+key), design.AmountText(amount)}
	}
	switch kind {
	case health.PayCut:
		return []line{row("income", b.Income), row("spending", b.Spending), row("cash", b.Cash)}
	case health.Bill:
		return []line{row("cash", b.Cash)}
	}
	return []line{row("owed", b.Owed)}
}

func shockOf(p health.Page, kind health.ShockKind) (health.Shock, bool) {
	for _, s := range p.Shocks {
		if s.Kind == kind {
			return s, true
		}
	}
	return health.Shock{}, false
}
