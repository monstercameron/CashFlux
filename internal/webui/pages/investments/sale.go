// SPDX-License-Identifier: MIT

package investments

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// sale is one sale to read: what it brought, for which shares, and a way to take it back.
func (p *page) sale(ctx context.Context) h.Node {
	sale := *p.follow(ctx)(rx.Untracked()).sale
	o := design.RecordOpts{
		Answer:  rx.Const([]design.Sentence{soldFor(ctx, sale)}),
		Actions: []widgets.Action{{ID: "transactions", Label: kit.Msg("web.investments.one.transactions"), Href: pageOf("/transactions", accountKey, sale.AccountID)}},
		Sections: []design.Section{
			{Title: kit.Msg("web.investments.facts"), Body: func(ctx context.Context) h.Node { return saleFacts(ctx, sale) }},
			{Title: kit.Msg("web.investments.sale.used"), Body: func(ctx context.Context) h.Node { return used(ctx, sale) }},
		},
	}
	if sale.CanEdit && sale.CanTakeBack {
		back := widgets.Action{ID: "take-back", Label: kit.Msg("web.investments.sale.undo"), OnClick: func() { p.takeBack(ctx, sale) }}
		o.Actions = append([]widgets.Action{back}, o.Actions...)
	}
	return design.Record(ctx, o)
}

func soldFor(ctx context.Context, sale investments.Sale) design.Sentence {
	if sale.Unclear {
		return design.Say("web.investments.sale.unclear", design.Word("shares", howMany(ctx, sale.Shares, sale.Unit)))
	}
	if sale.Wrong {
		return design.Say("web.investments.sale.wrong", design.Word("name", sale.Name), figure("amount", whole(sale.Received)))
	}
	key, gain := "web.investments.sale.noCost", ""
	if sale.Gain != nil {
		gain = whole(*sale.Gain)
		switch {
		case sale.Gain.IsPositive():
			key = "web.investments.sale.up"
		case sale.Gain.IsNegative():
			key = "web.investments.sale.down"
		default:
			key = "web.investments.sale.same"
		}
	}
	return design.Say(key, design.Word("shares", howMany(ctx, sale.Shares, sale.Unit)), design.Word("name", sale.Name), figure("amount", whole(sale.Received)), figure("gain", gain))
}

// saleFacts says how the gain divides by how long the shares were held.
func saleFacts(ctx context.Context, sale investments.Sale) h.Node {
	items := []widgets.Description{
		{Term: kit.Msg("web.investments.sale.day"), Value: kit.Lit(design.DayAlone(ctx, sale.Day, sale.Today))},
		{Term: kit.Msg("web.investments.fact.account"), Value: kit.Lit(sale.Account)},
	}
	part := func(key string, gain *money.Money) {
		if gain != nil {
			items = append(items, widgets.Description{Term: kit.Msg(key), Content: func(ctx context.Context) h.Node {
				return design.Amount(ctx, design.AmountOpts{Value: *gain, Signed: true})
			}})
		}
	}
	part("web.investments.sale.long", sale.Parts.Long)
	part("web.investments.sale.short", sale.Parts.Short)
	part("web.investments.sale.undated", sale.Parts.Undated)
	return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: items})
}

// used lists the purchases the shares came from. A sale from before CashFlux kept them says so.
func used(ctx context.Context, sale investments.Sale) h.Node {
	if len(sale.Used) == 0 {
		return says(ctx, rx.Const([]design.Sentence{design.Say("web.investments.sale.notKept")}))
	}
	rows := make([]design.Row, len(sale.Used))
	for i, part := range sale.Used {
		row := design.Row{ID: "undated-" + strconv.Itoa(i), Title: many(ctx, "web.investments.sale.count", part.Shares, sale.Unit), Signed: true, Detail: i18n.T(ctx, "web.investments.bought.undated")}
		if !part.Bought.IsZero() {
			row.ID = "used-" + strconv.Itoa(i)
			row.Detail = i18n.T(ctx, "web.investments.sale.boughtOn", i18n.Str("day", design.Day(ctx, part.Bought, sale.Today)))
		}
		if part.Gain != nil {
			row.Total = total(*part.Gain)
			if part.Gain.IsPositive() {
				row.Tone = design.Good
			}
		}
		rows[i] = row
	}
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.investments.sale.used"), Plain: true, Rows: rx.Const(rows)})
}

// takeBack deletes a sale and shows the holding, which has its shares again.
func (p *page) takeBack(ctx context.Context, sale investments.Sale) {
	p.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.TakeBack(ctx, sale.ID) },
		Done: kit.Msg("web.investments.sale.undone", i18n.Str("shares", howMany(ctx, sale.Shares, sale.Unit)), design.Named("name", sale.Name)),
		Then: func(kernel.Receipt) { p.open(panel{verb: design.OpenKey, id: sale.HoldingID}) },
	})
}
