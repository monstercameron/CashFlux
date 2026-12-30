// SPDX-License-Identifier: MIT

package debt

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// list shows the debts in the order to pay them, then the ones outside the plan with the reason.
func (p *plan) list(ctx context.Context, page rx.Getter[debt.Page]) h.Node {
	language := design.Tongue(ctx)
	title := kit.Fn(func(t *rx.Track) string {
		_ = language(t)
		now := page(t)
		if len(now.Planned.Rows) == 0 {
			return i18n.T(ctx, "web.debt.list.setup")
		}
		if now.Trying && now.Plan != nil {
			return i18n.T(ctx, "web.debt.list.try", i18n.Str("extra", design.AmountText(now.Plan.Chosen.Extra)))
		}
		return i18n.T(ctx, "web.debt.list")
	})
	return design.Rows(ctx, design.RowsOpts{Label: title, Title: title, Groups: func(t *rx.Track) []design.Group {
		_ = language(t)
		now := page(t)
		var out []design.Group
		if rows := now.Planned.Rows; len(rows) > 0 {
			out = append(out, design.Group{ID: "in", Title: i18n.T(ctx, "web.debt.in"), Total: &now.Planned.Total, Rows: each(rows, func(r debt.Row) design.Row { return planned(ctx, now, r) })})
		}
		if rows := now.Outside.Rows; len(rows) > 0 {
			out = append(out, design.Group{ID: "out", Title: i18n.T(ctx, "web.debt.out"), Total: &now.Outside.Total, Rows: each(rows, func(r debt.Row) design.Row { return p.outside(ctx, now, r) })})
		}
		return out
	}})
}

func each(rows []debt.Row, draw func(debt.Row) design.Row) []design.Row {
	out := make([]design.Row, len(rows))
	for i, r := range rows {
		out[i] = draw(r)
	}
	return out
}

func row(ctx context.Context, page debt.Page, r debt.Row) design.Row {
	out := design.Row{ID: r.AccountID, Title: r.Name, Href: openHref(r.AccountID)}
	if r.Owed != nil {
		out.Total = &kernel.Total{Amount: *r.Owed}
	}
	for _, late := range r.Late {
		out.Facts = append(out.Facts, design.LateFact(ctx, latePayment(late), page.Today))
	}
	if r.WrongBalance != nil && r.WrongBalance.IsPositive() {
		out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.debt.row.wrong", i18n.Str("amount", design.Whole(*r.WrongBalance))), Tone: design.Watch})
		if page.CanEdit {
			label := kit.Msg("web.debt.act.balance")
			out.Actions = []widgets.Action{{ID: "balance", Variant: kit.Ghost, Label: label, Href: confirmHref(r.AccountID)}}
			out.ActionLabels = []kit.Text{kit.Msg("web.debt.act.for", i18n.Str("action", label.Resolve(ctx)), design.Named("debt", r.Name))}
		}
	}
	return out
}

func planned(ctx context.Context, page debt.Page, r debt.Row) design.Row {
	out := row(ctx, page, r)
	done := design.Fact{Text: i18n.T(ctx, "web.debt.order.never"), Tone: design.Bad}
	if !r.Done.IsZero() {
		done = design.Fact{Text: i18n.T(ctx, "web.debt.row.done", i18n.Str("month", design.Month(r.Done)))}
	}
	if len(r.Late) == 0 || !r.Next.Passed(page.Today) { // else the row has said what to pay already
		out.Facts = append(out.Facts, design.Fact{Text: nextText(ctx, "web.debt.row.pay", r.Next, page.Today)})
	}
	out.Facts = append(out.Facts, done)
	if r.More != nil {
		out.Facts = append(out.Facts, design.Fact{Text: moreText(ctx, r.More)})
	}
	switch {
	case r.Rate == nil:
	case r.Rate.Sign() == 0:
		out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.debt.row.free")})
	default:
		out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.debt.row.rate", i18n.Str("rate", design.RateText(*r.Rate)))})
	}
	if r.NextRate != nil {
		out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.debt.row.nextRate", i18n.Str("rate", design.RateText(*r.NextRate)), i18n.Str("day", design.DayAlone(ctx, r.RateFrom, page.Today)))})
	}
	return out
}

// nextText says what to pay and by when, or since when it is due. Without a payment day it is due some time this month.
func nextText(ctx context.Context, key string, next debt.Next, today time.Time) string {
	amount := i18n.Str("amount", design.AmountText(next.ToPay()))
	if next.Day.IsZero() {
		return i18n.T(ctx, key+".month", amount)
	}
	if next.Day.Equal(today) {
		return i18n.T(ctx, key+".today", amount)
	}
	if next.Passed(today) {
		key += ".passed"
	}
	return i18n.T(ctx, key, amount, i18n.Str("day", design.Day(ctx, next.Day, today)))
}

// outside gives a debt that is not in the plan its reason, and the one button that settles it.
func (p *plan) outside(ctx context.Context, page debt.Page, r debt.Row) design.Row {
	out := row(ctx, page, r)
	fact := design.Fact{Text: i18n.T(ctx, "web.debt.why."+string(r.Reason), i18n.Str("currency", r.Currency)), Tone: design.Watch}
	action := widgets.Action{ID: "settle", Variant: kit.Ghost, Label: kit.Msg("web.debt.act." + string(r.Reason))}
	switch r.Reason {
	case debt.Chosen, debt.Mortgage:
		fact.Tone, action.Label = design.Plain, kit.Msg("web.debt.put")
		action.OnClick = func() { p.setInPlan(p.do, r, true) }
	case debt.RateMissing, debt.MinimumMissing, debt.BothMissing:
		action.Href = editHref(r.AccountID)
	case debt.ExchangeMissing:
		action.Href = ratesHref
	case debt.Overdrawn:
		if !page.CanMove {
			action.Label, action.Href = kit.Msg("web.debt.one.transactions"), transactionsHref(r.AccountID)
			break
		}
		var owed money.Money
		if r.Owed != nil {
			owed = *r.Owed
		}
		action.Href = design.MoveTo(r.AccountID, owed)
	case debt.LeftOut, debt.Damaged:
		fact.Tone, action.ID = design.Plain, ""
	}
	out.Facts = append(out.Facts, fact)
	if page.CanEdit && action.ID != "" {
		out.Actions = append(out.Actions, action)
		out.ActionLabels = append(out.ActionLabels, kit.Msg("web.debt.act.for", i18n.Str("action", action.Label.Resolve(ctx)), design.Named("debt", r.Name)))
	}
	return out
}
