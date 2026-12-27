// SPDX-License-Identifier: MIT

package credit

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// payments says for how many due dates a payment was found, for which ones none was, and for which
// ones it cannot be told. It calls none of them on time or late: a bank books a payment later than it
// was made, so the records do not show that.
func payments(ctx context.Context, page rx.Getter[credit.Page]) h.Node {
	title := kit.Fn(func(t *rx.Track) string {
		paid := page(t).Payments
		if paid.Judged == 0 {
			return i18n.T(ctx, "web.credit.paid.none")
		}
		return i18n.Plural(ctx, "web.credit.paid.title", float64(paid.Judged), i18n.Int("paid", paid.Paid), design.Count("count", paid.Judged))
	})
	return design.Panel(ctx, widgets.PanelOpts{
		Title: title, HeadingLevel: 2,
		Subtitle: kit.Fn(func(t *rx.Track) string {
			paid := page(t).Payments
			count := design.Count("count", paid.Unsure)
			switch {
			case paid.Judged == 0 && paid.Unsure == 0:
				return i18n.T(ctx, "web.credit.paid.empty")
			case paid.Judged == 0:
				return i18n.Plural(ctx, "web.credit.paid.onlyUnsure", float64(paid.Unsure), count)
			case paid.Unsure > 0:
				return months(ctx, paid) + ". " + i18n.Plural(ctx, "web.credit.paid.unsure", float64(paid.Unsure), count)
			}
			return months(ctx, paid)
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

func months(ctx context.Context, paid credit.Payments) string {
	return i18n.Plural(ctx, "web.credit.paid.months", float64(paid.Months), design.Count("count", paid.Months))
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
	case card.Judged == 0 && len(card.Unsure) == 0:
		row.Note = i18n.T(ctx, "web.credit.paid.empty")
		return row
	}
	if card.Judged > 0 {
		row.Reading = i18n.T(ctx, "web.credit.paid.card", i18n.Int("paid", card.Paid), design.Count("count", card.Judged))
	}
	if count := len(card.After); count > 0 {
		last := card.After[0]
		key := "web.credit.paid.after"
		if count > 1 {
			key += "More"
		}
		row.Facts = []design.Fact{{Text: i18n.Plural(ctx, key, float64(last.Days), design.Count("count", last.Days),
			design.Count("payments", count), i18n.Str("day", design.Day(ctx, last.Due, p.Today)))}}
	}
	if len(card.Missed) > 0 {
		notFound(ctx, p, card, &row)
	}
	var found []credit.Credit
	for _, due := range card.Unsure {
		found = append(found, due.Credits...)
	}
	if len(found) > 0 {
		text := unsure(ctx, p, found)
		if row.Note == "" {
			row.Note = text
		} else {
			row.Facts = append(row.Facts, design.Fact{Text: text})
		}
		row.Actions = append(row.Actions, came(card.AccountID, found))
	}
	return row
}

// notFound names the last due date without a payment, and leads to the days in which one was looked for.
func notFound(ctx context.Context, p credit.Page, card credit.CardPayments, row *design.Row) {
	last := card.Missed[0]
	day := i18n.Str("day", design.Day(ctx, last.Due, p.Today))
	row.NoteTone, row.Note = design.Watch, i18n.T(ctx, "web.credit.paid.missing", day)
	if count := len(card.Missed); count > 1 {
		row.Note = i18n.Plural(ctx, "web.credit.paid.missingMore", float64(count), design.Count("count", count), day)
	}
	row.Actions = []widgets.Action{{
		ID: "transactions", Label: kit.Msg("web.credit.paid.look"), Variant: kit.Ghost,
		Href: entries(card.AccountID, last.From, last.To),
	}}
}
