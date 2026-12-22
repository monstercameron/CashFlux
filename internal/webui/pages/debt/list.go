// SPDX-License-Identifier: MIT

package debt

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// list shows the debts in the order to pay them, then the ones outside the plan with the reason.
func (d *debts) list(ctx context.Context, page rx.Getter[debt.Page]) h.Node {
	title := kit.Fn(func(t *rx.Track) string {
		if p := page(t); p.Trying && p.Plan != nil {
			return i18n.T(ctx, "web.debt.list.try", i18n.Str("extra", design.AmountText(p.Plan.Chosen.Extra)))
		}
		return i18n.T(ctx, "web.debt.list")
	})
	return design.Rows(ctx, design.RowsOpts{Label: title, Title: title, Groups: func(t *rx.Track) []design.Group {
		p := page(t)
		var out []design.Group
		if rows := p.Planned.Rows; len(rows) > 0 {
			out = append(out, design.Group{ID: "in", Title: i18n.T(ctx, "web.debt.in"), Total: &p.Planned.Total, Rows: each(rows, func(r debt.Row) design.Row { return planned(ctx, p, r) })})
		}
		if rows := p.Outside.Rows; len(rows) > 0 {
			out = append(out, design.Group{ID: "out", Title: i18n.T(ctx, "web.debt.out"), Total: &p.Outside.Total, Rows: each(rows, func(r debt.Row) design.Row { return d.outside(ctx, p, r) })})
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

func row(r debt.Row) design.Row {
	out := design.Row{ID: r.AccountID, Title: r.Name, Href: accountHref(r.AccountID)}
	if r.Owed != nil {
		out.Total = &kernel.Total{Amount: *r.Owed}
	}
	return out
}

func planned(ctx context.Context, page debt.Page, r debt.Row) design.Row {
	out := row(r)
	amount := i18n.Str("amount", design.AmountText(r.Next.Amount))
	pay := i18n.T(ctx, "web.debt.row.pay.month", amount)
	if !r.Next.Day.IsZero() {
		pay = i18n.T(ctx, "web.debt.row.pay", amount, i18n.Str("day", design.Day(ctx, r.Next.Day, page.Today)))
	}
	done := design.Fact{Text: i18n.T(ctx, "web.debt.order.never"), Tone: design.Bad}
	if !r.Done.IsZero() {
		done = design.Fact{Text: i18n.T(ctx, "web.debt.row.done", i18n.Str("month", design.Month(r.Done)))}
	}
	out.Facts = []design.Fact{{Text: pay}, done}
	switch {
	case r.Rate == nil:
	case r.Rate.Sign() == 0:
		out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.debt.row.free")})
	default:
		out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.debt.row.rate", i18n.Str("rate", design.RateText(*r.Rate)))})
	}
	return out
}

// outside gives a debt that is not in the plan its reason, and the one button that settles it.
func (d *debts) outside(ctx context.Context, page debt.Page, r debt.Row) design.Row {
	out := row(r)
	fact := design.Fact{Text: i18n.T(ctx, "web.debt.why."+string(r.Reason), i18n.Str("currency", r.Currency)), Tone: design.Watch}
	action := widgets.Action{ID: "settle", Variant: kit.Ghost, Label: kit.Msg("web.debt.act." + string(r.Reason))}
	switch r.Reason {
	case debt.Chosen, debt.Mortgage:
		fact.Tone, action.Label = design.Plain, kit.Msg("web.debt.put")
		action.OnClick = func() { d.putIn(r) }
	case debt.RateMissing, debt.MinimumMissing, debt.BothMissing:
		action.Href = editHref(r.AccountID)
	case debt.ExchangeMissing:
		action.Href = ratesHref
	case debt.Overdrawn:
		action.Href = moveHref(r.AccountID)
	case debt.LeftOut, debt.Damaged:
		fact.Tone, action.ID = design.Plain, ""
	}
	out.Facts = []design.Fact{fact}
	if page.CanEdit && action.ID != "" {
		out.Actions = []widgets.Action{action}
	}
	return out
}

func (d *debts) putIn(r debt.Row) {
	d.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return d.area.SetInPlan(ctx, r.AccountID, true) },
		Done: kit.Msg("web.debt.put.done", i18n.Str("debt", r.Name)),
		Then: func(kernel.Receipt) { d.data.Reload() },
	})
}
