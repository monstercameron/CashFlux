// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// earlierTitle names the section with earlier payments by what they have in common.
func earlierTitle(d transactions.Details) string {
	switch {
	case d.Usual == nil && d.Similar != nil && !d.Similar.ByShop:
		return "similar"
	case d.Flow == transactions.In:
		return "earlier"
	}
	return "shop"
}

// earlierAction puts "Show all" at the right end of the section heading for payments at the same shop.
func (p *ledger) earlierAction(d transactions.Details) *widgets.Action {
	if d.Usual == nil && (d.Similar == nil || !d.Similar.ByShop) {
		return nil
	}
	words := without(append(slices.Clone(lookKeys), verbs...)...)
	words[shopKey], words[monthsKey] = d.Payee, "12"
	label := kit.Msg("web.transactions.shop.all")
	if d.Usual != nil && d.Usual.Listed > 0 {
		label = kit.Msg("web.transactions.group.all", design.Count("count", d.Usual.Listed))
	}
	return &widgets.Action{ID: "shop-all", Label: label, Variant: kit.Ghost, OnClick: func() { p.show(words) }}
}

// earlier says what this shop costs and shows the last payments there, so that one out of the ordinary
// stands out. A shop without any shows what is similar.
func (p *ledger) earlier(ctx context.Context, d transactions.Details) h.Node {
	var out []h.Item
	if d.Usual != nil {
		out = append(out, design.Record(ctx, design.RecordOpts{Answer: rx.Const(usually(d))}))
	}
	if d.Similar != nil {
		title := "sec." + earlierTitle(d)
		rows := p.earlierRows(ctx, d)
		out = append(out, h.IfElse(p.phone,
			func(ctx context.Context) h.Node { return plainRows(ctx, title, rows) },
			func(ctx context.Context) h.Node {
				return design.RecordTable(ctx, design.RecordTableOpts{
					Plain:   true,
					Label:   kit.Msg("web.transactions." + title),
					Rows:    rx.Const(rows),
					Columns: earlierColumns(d.Similar.ByShop),
				})
			}))
	}
	return h.Fragment(out...)
}

func earlierColumns(byShop bool) []design.RecordColumn {
	if !byShop {
		return []design.RecordColumn{
			{ID: "payee", Title: kit.Msg("web.transactions.head.payee"), Part: design.NamePart},
			{ID: "day", Title: kit.Msg("web.transactions.head.day"), Part: design.FactPart, Fact: 0, Short: true},
			{ID: "amount", Title: kit.Msg("web.transactions.head.amount"), Part: design.FigurePart},
		}
	}
	return []design.RecordColumn{
		{ID: "day", Title: kit.Msg("web.transactions.head.day"), Part: design.NamePart, Short: true},
		{ID: "category", Title: kit.Msg("web.transactions.head.category"), Part: design.FactPart, Fact: 0},
		{ID: "amount", Title: kit.Msg("web.transactions.head.amount"), Part: design.FigurePart},
	}
}

func usually(d transactions.Details) []design.Sentence {
	low, high := design.AmountText(d.Usual.Low), design.AmountText(d.Usual.High)
	pays := design.Say("web.transactions.shop.usual", design.Figure("low", low, design.Plain), design.Figure("high", high, design.Plain))
	if low == high {
		pays = design.Say("web.transactions.shop.about", design.Figure("amount", low, design.Plain))
	}
	return []design.Sentence{pays, design.SayCount("web.transactions.shop.sum", d.Usual.Count, design.Word("amount", design.AmountText(d.Usual.Total)))}
}

// earlierRows name the day of a payment at the same shop, and the shop of any other.
func (p *ledger) earlierRows(ctx context.Context, d transactions.Details) []design.Row {
	openLink := p.rowLinkers(false).open
	rows := make([]design.Row, len(d.Similar.Rows))
	for i, past := range d.Similar.Rows {
		day := design.DayStarts(ctx, past.Day, d.Today)
		row := design.Row{ID: past.ID, Title: day, Href: openLink.of(past.ID), Signed: true, Total: &kernel.Total{Amount: past.Amount}}
		switch {
		case !d.Similar.ByShop:
			row.Title, row.Facts = titleOf(ctx, past), []design.Fact{{Text: day}}
		case past.Category != "":
			row.Facts = []design.Fact{{Text: past.Category, Sign: iconOf(past)}}
		case past.NoCategory:
			row.Facts = []design.Fact{{Text: i18n.T(ctx, "web.transactions.category.none")}}
		}
		rows[i] = row
	}
	return rows
}
