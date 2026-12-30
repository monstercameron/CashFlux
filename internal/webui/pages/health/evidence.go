// SPDX-License-Identifier: MIT

package health

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func keptKey(prefix string) keyed {
	return func(p health.Page) string { return prefix + string(have(p.Kept).Case) }
}

// keptSays names the loan payments that are transfers, because they are not in what is kept.
func keptSays(p health.Page) string {
	if k := have(p.Kept); k.Case == health.Keeps && k.Debts != nil {
		return "web.health.kept.says.keeps.loans"
	}
	return keptKey("web.health.kept.says.")(p)
}

func keptWords(ctx context.Context, p health.Page) []design.Part {
	k := have(p.Kept)
	out := []design.Part{
		design.Figure("amount", whole(k.Left), design.Plain), design.Figure("percent", design.Percent(k.Percent), design.Plain), design.Figure("out", whole(k.Out), design.Plain),
		design.Word("period", period(ctx, p)),
	}
	if k.Debts != nil {
		out = append(out, design.Figure("loans", whole(*k.Debts), design.Plain))
	}
	return out
}

func keptWorked(ctx context.Context, p health.Page) []line {
	k, left := have(p.Kept), "web.health.kept.left"
	if k.Case != health.Keeps {
		left = "web.health.kept.over"
	}
	out := []line{amountLine(ctx, "web.health.kept.in", k.In), amountLine(ctx, "web.health.kept.out", k.Out), amountLine(ctx, left, k.Left)}
	if k.Debts != nil {
		out = append(out, amountLine(ctx, "web.health.kept.loans", *k.Debts))
	}
	return out
}

func keptNotes(ctx context.Context, p health.Page) []string {
	out := []string{average(ctx, p)}
	if have(p.Kept).Debts != nil {
		out = append(out, i18n.T(ctx, "web.health.kept.transfers"))
	}
	if bills := have(p.Kept).Bills.Amount; !bills.IsZero() {
		out = append(out, i18n.T(ctx, "web.health.kept.bills", i18n.Str("amount", whole(bills))))
	}
	return out
}

func keptActions(p health.Page) []widgets.Action {
	transactions := at("/transactions")
	if n := len(p.Months); n > 0 {
		transactions = at("/transactions", "from", dayWord(p.Months[0].From), "to", dayWord(p.Months[n-1].To))
	}
	return []widgets.Action{link("transactions", transactions), link("bills", "/recurring")}
}

func monthRows(ctx context.Context, p health.Page) []design.Row {
	rows := make([]design.Row, len(p.Months))
	for i, m := range p.Months {
		rows[i] = design.Row{ID: dayWord(m.From), Title: design.Month(m.From), Href: at("/transactions", "from", dayWord(m.From), "to", dayWord(m.To)),
			Detail: i18n.T(ctx, "web.health.kept.month", i18n.Str("in", whole(m.In)), i18n.Str("out", whole(m.Out))), Total: &kernel.Total{Amount: m.Kept}, Signed: true}
	}
	return rows
}

func habitRows(ctx context.Context, p health.Page) []design.Row {
	var rows []design.Row
	for _, h := range have(p.Kept).Higher {
		rows = append(rows, design.Row{ID: h.CategoryID, Title: h.Name, Href: at("/transactions", "category", h.CategoryID, "from", dayWord(h.From), "to", dayWord(h.To)),
			Detail: i18n.T(ctx, "web.health.kept.habit", i18n.Str("amount", whole(h.Recent)), i18n.Str("usual", whole(h.Usual)))})
	}
	return rows
}

func reserveKey(prefix string) keyed {
	return func(p health.Page) string {
		if !have(p.Reserve).Cash.IsPositive() {
			return prefix + "none"
		}
		return prefix + "lasts"
	}
}

func reserveWords(ctx context.Context, p health.Page) []design.Part {
	return []design.Part{design.Figure("months", design.Months(ctx, have(p.Reserve).Tenths), design.Plain)}
}

func paymentsKey(prefix string) keyed {
	return func(p health.Page) string { return prefix + string(have(p.Payments).Case) }
}

func paymentsWords(ctx context.Context, p health.Page) []design.Part {
	d := have(p.Payments)
	return []design.Part{design.Figure("amount", whole(d.Month), design.Plain), design.Figure("percent", design.Percent(d.Percent), design.Plain), design.Word("period", period(ctx, p))}
}

func debtRows(ctx context.Context, p health.Page) []design.Row {
	var rows []design.Row
	for _, d := range have(p.Payments).Debts {
		row := design.Row{ID: d.ID, Title: d.Name, Href: at("/debt", design.OpenKey, d.ID)}
		if d.Known {
			row.Total = &kernel.Total{Amount: d.Amount}
		} else {
			row.Detail = i18n.T(ctx, "web.health.payments.unknown")
		}
		rows = append(rows, row)
	}
	return rows
}

func countBudgets(key string) func(context.Context, health.Page) design.Sentence {
	return func(_ context.Context, p health.Page) design.Sentence {
		b := have(p.Budgets)
		return design.SayCount(key, b.Count, design.Figure("kept", design.CountText(b.Kept), design.Plain), design.Figure("over", design.CountText(len(b.Over)), design.Plain))
	}
}

func budgetsOver(ctx context.Context, p health.Page) string {
	if over := len(have(p.Budgets).Over); over > 0 {
		return design.Plural(ctx, "web.health.budgets.is.over", over)
	}
	return i18n.T(ctx, "web.health.budgets.is.none")
}

// budgetsOf is the address of the budgets that are judged, with one of them open or none.
func budgetsOf(p health.Page, id string) string {
	b := have(p.Budgets)
	if !b.Last {
		return at("/budgets", design.OpenKey, id)
	}
	return at("/budgets", "month", b.Month.Format("2006-01"), design.OpenKey, id)
}

func overRows(ctx context.Context, p health.Page) []design.Row {
	var rows []design.Row
	for _, b := range have(p.Budgets).Over {
		rows = append(rows, design.Row{ID: b.ID, Title: design.BudgetName(ctx, b.ID, b.Name), Href: budgetsOf(p, b.ID), Tone: design.Bad,
			Reading: i18n.T(ctx, "web.health.budgets.overBy", i18n.Str("amount", design.AmountText(b.Amount)))})
	}
	return rows
}

func cardWords(_ context.Context, p health.Page) []design.Part {
	c := have(p.Cards)
	return []design.Part{design.Figure("amount", whole(c.Owed), design.Plain), design.Figure("percent", design.Percent(c.Percent), design.Plain)}
}

func cardRows(ctx context.Context, p health.Page) []design.Row {
	var rows []design.Row
	for _, c := range have(p.Cards).Cards {
		row := design.Row{ID: c.ID, Title: c.Name, Href: at("/debt", design.OpenKey, c.ID)}
		if c.Limit == nil {
			row.Total, row.Detail = &kernel.Total{Amount: c.Amount}, i18n.T(ctx, "web.health.cards.nolimit")
		} else {
			row.Reading = i18n.T(ctx, "web.health.cards.card", i18n.Str("amount", whole(c.Amount)), i18n.Str("limit", whole(*c.Limit)))
		}
		rows = append(rows, row)
	}
	return rows
}

func worthKey(prefix string) keyed {
	return func(p health.Page) string { return prefix + string(have(p.Worth).Way) }
}

func worthWords(ctx context.Context, p health.Page) []design.Part {
	w := have(p.Worth)
	return []design.Part{
		design.Figure("amount", whole(w.Now), design.Plain), design.Figure("percent", design.Percent(w.Percent), design.Plain), design.Word("day", design.Day(ctx, w.Day, p.Today)),
	}
}

func itemRows(items []health.Item, address func(id string) string) []design.Row {
	rows := make([]design.Row, len(items))
	for i, item := range items {
		rows[i] = design.Row{ID: item.ID, Title: item.Name, Href: address(item.ID), Total: &kernel.Total{Amount: item.Amount}}
	}
	return rows
}

func amountLine(ctx context.Context, key string, amount money.Money) line {
	return line{i18n.T(ctx, key), design.AmountText(amount)}
}

// period is the whole months that income and what is kept are the average of: "Sep to Nov". Home says the
// same of the month that runs, so both name their time.
func period(ctx context.Context, p health.Page) string {
	n := len(p.Months)
	switch n {
	case 0:
		return ""
	case 1:
		return design.ShortMonth(p.Months[0].From)
	}
	return i18n.T(ctx, "web.health.time.span", i18n.Str("from", design.ShortMonth(p.Months[0].From)), i18n.Str("to", design.ShortMonth(p.Months[n-1].From)))
}

// average names the months an average is from.
func average(ctx context.Context, p health.Page) string {
	if len(p.Months) == 1 {
		return i18n.T(ctx, "web.health.part.one", i18n.Str("month", design.Month(p.Months[0].From)))
	}
	return design.Plural(ctx, "web.health.part.average", len(p.Months))
}

func link(id, address string) widgets.Action {
	return widgets.Action{ID: id, Label: kit.Msg("web.health.open." + id), Href: address}
}

func opens(id, address string) func(health.Page) []widgets.Action {
	return func(health.Page) []widgets.Action { return []widgets.Action{link(id, address)} }
}
