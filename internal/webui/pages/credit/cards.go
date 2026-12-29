// SPDX-License-Identifier: MIT

package credit

import (
	"context"
	"net/url"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// cards says for each card how much of its limit is used, and what would bring it down.
func cards(ctx context.Context, page rx.Getter[credit.Page]) h.Node {
	language := design.Tongue(ctx)
	title := kit.Fn(func(t *rx.Track) string {
		_ = language(t)
		p := page(t)
		return i18n.T(ctx, whose(p, "web.credit.cards"), design.Named("member", p.Member))
	})
	return design.Rows(ctx, design.RowsOpts{Label: title, Title: title, Rows: func(t *rx.Track) []design.Row {
		_ = language(t)
		p := page(t)
		rows := make([]design.Row, len(p.Cards))
		for i, card := range p.Cards {
			rows[i] = cardRow(ctx, p, card)
		}
		return rows
	}})
}

// tones are the colours of the bar and of the words beside it. A card without a use has neither.
var tones = map[credit.State]design.Tone{
	credit.Within: design.Good, credit.InFavor: design.Good, credit.Above: design.Watch, credit.Over: design.Bad,
}

func cardRow(ctx context.Context, p credit.Page, card credit.Card) design.Row {
	row := design.Row{ID: card.AccountID, Title: card.Name, Href: "?" + design.OpenKey + "=" + url.QueryEscape(card.AccountID)}
	if tone, used := tones[card.State]; used {
		row.Tone = tone
		row.Reading = i18n.T(ctx, "web.credit.used", i18n.Str("percent", percent(card.Percent)))
		row.Meter = &design.Meter{Percent: card.Percent, Marker: card.Target, Tone: tone,
			MarkerText: i18n.T(ctx, "web.credit.marker", i18n.Str("percent", percent(card.Target)))}
		row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.credit.of",
			i18n.Str("owed", design.AmountText(card.Owed)), i18n.Str("limit", design.AmountText(card.Limit)))})
	} else if !card.Owed.IsZero() {
		row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, whose(p, "web.credit.owes"),
			i18n.Str("amount", design.AmountText(card.Owed)), design.Named("member", p.Member))})
	}
	for _, late := range card.Late {
		row.Facts = append(row.Facts, design.LateFact(ctx, latePayment(late), p.Today))
	}
	if !card.Due.IsZero() && !saysLate(card) {
		row.Facts = append(row.Facts, design.Fact{Text: due(ctx, p, card)})
	}
	if !card.Favor.IsZero() {
		row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.credit.favor", i18n.Str("amount", design.AmountText(card.Favor)))})
	}
	advise(ctx, p, card, &row)
	if card.MissingMinimum {
		row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.credit.missingMinimum"), Tone: design.Watch})
		if p.CanEdit && !slices.ContainsFunc(row.Actions, func(a widgets.Action) bool { return a.ID == "edit" }) {
			act := edit("addMinimum", card.AccountID)
			act.ID = "minimum"
			row.Actions = append(row.Actions, act)
		}
	}
	if len(card.DueUnsure) > 0 {
		row.Facts = append(row.Facts, design.Fact{Text: unsure(ctx, p, card.DueUnsure)})
		row.Actions = append(row.Actions, came(card.AccountID, card.DueUnsure))
	}
	return row
}

// saysLate reports whether the next payment is one that is late, which the row says already.
func saysLate(card credit.Card) bool {
	return slices.ContainsFunc(card.Late, func(l credit.Late) bool { return l.Day.Equal(card.Due) })
}

// due says when the next payment is due, or that it is there already. Its day can have passed: the payment may still be
// booked, or was made after it. Today it says that nothing was paid yet, unless money came in that may be the payment.
func due(ctx context.Context, p credit.Page, card credit.Card) string {
	day, passed := i18n.Str("day", design.Day(ctx, card.Due, p.Today)), ""
	if card.Due.Before(p.Today) {
		passed = ".passed"
	}
	switch {
	case !card.DuePaid && card.Owed.IsZero() && card.State != credit.Unbalanced:
		// The kernel names a day for a card that owes nothing only when the app books a payment then.
		return i18n.T(ctx, "web.credit.due.booked", day)
	case card.DuePaid && card.PaidOn.IsZero():
		return i18n.T(ctx, "web.credit.due.marked"+passed, day)
	case card.DuePaid:
		return i18n.T(ctx, "web.credit.due.paid"+passed, i18n.Str("paid", design.Day(ctx, card.PaidOn, p.Today)), day)
	case card.DueLeast != nil:
		return i18n.T(ctx, "web.credit.due.least"+passed, i18n.Str("amount", design.AmountText(*card.DueLeast)), day)
	case card.Due.Equal(p.Today) && len(card.DueUnsure) == 0:
		return i18n.T(ctx, "web.credit.due.today")
	}
	return i18n.T(ctx, "web.credit.due"+passed, day)
}

// advise adds what can be done about a card, and the button for it.
func advise(ctx context.Context, p credit.Page, card credit.Card, row *design.Row) {
	amount := i18n.Str("amount", design.AmountText(card.Pay))
	switch card.State {
	case credit.Above, credit.Over:
		row.Note = i18n.T(ctx, "web.credit.toPay", amount)
		if card.State == credit.Over {
			row.Note = i18n.T(ctx, "web.credit.over", i18n.Str("excess", design.AmountText(card.Excess)), amount)
		}
		if !card.Closes.IsZero() {
			row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.credit.closes", i18n.Str("day", design.Day(ctx, card.Closes, p.Today)))})
		}
		if p.CanPay {
			row.Actions = []widgets.Action{pay(card.AccountID, card.Pay)}
		}
	case credit.NoLimit:
		row.Note = i18n.T(ctx, "web.credit.noLimit")
		if p.CanEdit {
			row.Actions = []widgets.Action{edit("addLimit", card.AccountID)}
		}
	case credit.NoRate:
		row.Note = i18n.T(ctx, "web.credit.noRate", i18n.Str("currencies", design.Listed(ctx, card.Missing)))
		if p.CanEdit {
			row.Actions = []widgets.Action{{ID: "rate", Label: kit.Msg("web.credit.addRate"), Variant: kit.Outline, Href: "/settings?view=currencies"}}
		}
	case credit.Unbalanced:
		row.Note, row.NoteTone = i18n.T(ctx, "web.credit.unbalanced"), design.Watch
	}
}

// edit opens the form of the account, for something that is missing in it.
func edit(label, accountID string) widgets.Action {
	return widgets.Action{ID: "edit", Label: kit.Msg("web.credit." + label), Variant: kit.Outline, Href: "/accounts?edit=" + url.QueryEscape(accountID)}
}

func percent(n int) string { return strconv.Itoa(n) + design.PercentMark() }
