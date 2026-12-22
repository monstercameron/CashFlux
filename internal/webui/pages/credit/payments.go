// SPDX-License-Identifier: MIT

package credit

import (
	"context"
	"net/url"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// payments says for how many due dates a payment was found, and for which ones none was.
func payments(ctx context.Context, page rx.Getter[credit.Page]) h.Node {
	title := kit.Fn(func(t *rx.Track) string {
		paid := page(t).Payments
		if paid.Judged == 0 {
			return i18n.T(ctx, "web.credit.paid.none")
		}
		return i18n.Plural(ctx, "web.credit.paid.title", float64(paid.Judged), i18n.Int("paid", paid.Paid), i18n.Int("count", paid.Judged))
	})
	return widgets.Panel(ctx, widgets.PanelOpts{
		Title: title, HeadingLevel: 2, Padding: widgets.PaddingNone,
		Subtitle: kit.Fn(func(t *rx.Track) string {
			paid := page(t).Payments
			if paid.Judged == 0 {
				return i18n.T(ctx, "web.credit.paid.empty")
			}
			return i18n.Plural(ctx, "web.credit.paid.months", float64(paid.Months), i18n.Int("count", paid.Months))
		}),
		Body: func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: title, Plain: true, Rows: func(t *rx.Track) []design.Row {
				p := page(t)
				rows := make([]design.Row, len(p.Payments.Cards))
				for i, card := range p.Payments.Cards {
					rows[i] = paidRow(ctx, p, card)
				}
				return rows
			}})
		},
	})
}

func paidRow(ctx context.Context, p credit.Page, card credit.CardPayments) design.Row {
	row := design.Row{ID: card.AccountID, Title: card.Name}
	switch {
	case !card.HasDay:
		row.Note = i18n.T(ctx, "web.credit.paid.noDay")
		if p.CanEdit {
			row.Actions = []widgets.Action{edit("paid.addDay", card.AccountID)}
		}
		return row
	case card.Judged == 0:
		row.Note = i18n.T(ctx, "web.credit.paid.empty")
		return row
	}
	row.Reading = i18n.T(ctx, "web.credit.paid.card", i18n.Int("paid", card.Paid), i18n.Int("count", card.Judged))
	if len(card.Missed) == 0 {
		return row
	}
	last := card.Missed[0]
	day := i18n.Str("day", design.Day(ctx, last.Due, p.Today))
	row.NoteTone, row.Note = design.Watch, i18n.T(ctx, "web.credit.paid.missing", day)
	if count := len(card.Missed); count > 1 {
		row.Note = i18n.Plural(ctx, "web.credit.paid.missingMore", float64(count), i18n.Int("count", count), day)
	}
	row.Actions = []widgets.Action{{
		ID: "transactions", Label: kit.Msg("web.credit.paid.look"), Variant: kit.Ghost,
		Href: "/transactions?" + url.Values{
			"account": {card.AccountID}, "from": {last.From.Format(time.DateOnly)}, "to": {last.To.Format(time.DateOnly)},
		}.Encode(),
	}}
	return row
}
