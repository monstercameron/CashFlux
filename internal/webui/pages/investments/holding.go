// SPDX-License-Identifier: MIT

package investments

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// holding is one holding to read: what it is worth, where its shares came from, what it paid out.
func (p *page) holding(ctx context.Context) h.Node {
	open := p.follow(ctx)
	now := func(t *rx.Track) investments.Holding { return *open(t).holding }
	// Of an unclear holding only the currency can be said, or it can be deleted. One whose numbers cannot be right
	// can only be deleted.
	type can struct{ edit, trade, wrong, expired bool }
	return h.Key(func(t *rx.Track) can {
		held := now(t)
		return can{held.CanEdit, held.CanEdit && !held.Unclear && !held.Wrong, held.Wrong, held.Expired}
	}, func(ctx context.Context, may can) h.Node {
		id, canEdit := now(rx.Untracked()).ID, may.trade
		transactions := widgets.MenuEntry{ID: "transactions", Label: kit.Msg("web.investments.one.transactions"), OnSelect: func() {
			p.rc.Navigate(pageOf("/transactions", accountKey, now(rx.Untracked()).AccountID))
		}}
		o := design.RecordOpts{
			More:   []widgets.MenuEntry{transactions},
			Answer: func(t *rx.Track) []design.Sentence { return holds(ctx, now(t)) },
		}
		remove := widgets.MenuEntry{ID: "remove", Label: kit.Msg("web.investments.one.remove"), Tone: widgets.ToneDanger, OnSelect: func() { p.remove(now(rx.Untracked())) }}
		if may.edit && may.wrong {
			o.Main = &widgets.Action{ID: "remove", Label: remove.Label, OnClick: remove.OnSelect}
		} else if may.edit && !may.trade {
			o.Main = &widgets.Action{ID: currencyKey, Label: kit.Msg("web.investments.unclear.answer"), OnClick: func() { p.open(panel{verb: currencyKey, id: now(rx.Untracked()).AccountID}) }}
			o.More = []widgets.MenuEntry{transactions, remove}
		}
		if canEdit {
			to := func(verb string) func() { return func() { p.open(panel{verb: verb, id: id}) } }
			o.Main = &widgets.Action{ID: priceKey, Label: kit.Msg("web.investments.one.price"), OnClick: to(priceKey)}
			o.Actions = []widgets.Action{
				{ID: buyKey, Label: kit.Msg("web.investments.one.buy"), OnClick: to(buyKey)},
				{ID: sellKey, Label: kit.Msg("web.investments.one.sell"), OnClick: to(sellKey)},
			}
			o.More = []widgets.MenuEntry{
				{ID: incomeKey, Label: kit.Msg("web.investments.one.income"), OnSelect: to(incomeKey)},
				{ID: editKey, Label: kit.Msg("web.investments.one.edit"), OnSelect: to(editKey)},
				transactions,
				remove,
			}
			if may.expired { // it has no price any more: what is left to do is to say what came of it
				o.Main, o.Actions = &widgets.Action{ID: sellKey, Label: kit.Msg("web.investments.one.ended"), OnClick: to(sellKey)}, nil
			}
		}
		o.Sections = []design.Section{
			{Title: kit.Msg("web.investments.facts"), Body: func(ctx context.Context) h.Node { return facts(ctx, now) }},
			{Title: kit.Msg("web.investments.bought"), Body: func(ctx context.Context) h.Node { return p.bought(ctx, now, canEdit) }},
			{Title: kit.Msg("web.investments.paid"), Body: func(ctx context.Context) h.Node { return paid(ctx, now) }},
			{
				Title: kit.Msg("web.investments.sold"), When: func(t *rx.Track) bool { return len(now(t).Sales) > 0 },
				Body: func(ctx context.Context) h.Node {
					return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.investments.sold"), Plain: true, Limit: atFirst, Rows: func(t *rx.Track) []design.Row {
						holding := now(t)
						return soldRows(ctx, holding.Today, holding.Sales)
					}})
				},
			},
		}
		return design.Record(ctx, o)
	})
}

// holds is the answer about a holding. It doubts the figure when the purchases add up to more shares
// than there are.
func holds(ctx context.Context, held investments.Holding) []design.Sentence {
	out := []design.Sentence{worthOf(ctx, held.Row, held.Today)}
	if held.Explained != nil {
		out = append(out, design.Say("web.investments.one.differ", design.Word("held", howMany(ctx, held.Shares, held.Unit)), design.Word("bought", decimal(*held.Explained, 0))))
	}
	return out
}

func worthOf(ctx context.Context, r investments.Row, today time.Time) design.Sentence {
	if r.Expired {
		return design.Say("web.investments.one.expired", design.Word("day", design.Day(ctx, r.Expires, today)))
	}
	if r.Wrong {
		return design.Say("web.investments.one.wrong")
	}
	if r.Unclear {
		return design.Say("web.investments.one.unclear")
	}
	if r.Value == nil {
		return design.Say("web.investments.one.noPrice")
	}
	worth, key := figure("amount", whole(*r.Value)), "web.investments.one.noCost"
	if r.Gain == nil {
		return design.Say(key, worth)
	}
	switch {
	case r.Gain.IsPositive():
		key = "web.investments.one.up"
	case r.Gain.IsNegative():
		key = "web.investments.one.down"
	default:
		key = "web.investments.one.same"
	}
	return design.Say(key, worth, figure("gain", whole(*r.Gain)))
}

func facts(ctx context.Context, now rx.Getter[investments.Holding]) h.Node {
	return design.Rewritten(ctx, func(t *rx.Track) string { return string(now(t).Stamp) + now(t).Today.Format(time.DateOnly) }, func(ctx context.Context) h.Node {
		held := now(rx.Untracked())
		var items []widgets.Description
		add := func(key, value string) {
			if value != "" {
				items = append(items, widgets.Description{Term: kit.Msg("web.investments.fact." + key), Value: kit.Lit(value)})
			}
		}
		if !held.Wrong {
			add("shares", howMany(ctx, held.Shares, held.Unit))
		}
		if !held.Expires.IsZero() {
			add("expires", design.DayAlone(ctx, held.Expires, held.Today))
		}
		if !held.Unclear && !held.Wrong && !held.Expired {
			add("price", priced(ctx, held.Price, held.Priced, held.Today))
		}
		cost := i18n.T(ctx, "web.investments.fact.unknown")
		if held.Cost != nil {
			cost = design.AmountText(*held.Cost)
		}
		add("paid", cost)
		if held.Each != nil && held.Each.Units > 0 { // rounded, so that it may not multiply back to the cost
			add("each", i18n.T(ctx, "web.investments.fact.each.about", i18n.Str("price", price(*held.Each))))
		}
		add("account", held.Account)
		add("ticker", held.Ticker)
		add("kind", i18n.T(ctx, classKey(held.Details.Class)))
		if held.Details.Fee != nil {
			add("fee", i18n.T(ctx, "web.investments.mix.share", i18n.Str("percent", decimal(*held.Details.Fee, 0))))
		}
		add("industry", held.Details.Industry)
		add("region", held.Details.Region)
		return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: items})
	})
}

// bought lists the purchases, and at the end the shares nobody has given a day for.
func (p *page) bought(ctx context.Context, now rx.Getter[investments.Holding], canEdit bool) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.investments.bought"), Plain: true, Limit: atFirst, Rows: func(t *rx.Track) []design.Row {
		held := now(t)
		var rows []design.Row
		for _, purchase := range held.Purchases {
			row := design.Row{
				ID: purchase.ID, Title: many(ctx, "web.investments.bought.count", purchase.Shares, held.Unit), Note: purchase.Note,
				Facts: []design.Fact{{Text: design.DayAlone(ctx, purchase.Day, held.Today)}, {Text: i18n.T(ctx, heldKey(purchase.Long))}},
			}
			if !purchase.CostUnknown && !held.Unclear {
				row.Total = total(purchase.Paid)
			}
			if canEdit {
				row.Menu = []widgets.MenuEntry{{ID: "edit", Label: kit.Msg("web.investments.bought.edit"), OnSelect: func() {
					p.open(panel{verb: purchaseKey, id: held.ID, purchase: purchase.ID})
				}}, {ID: "remove", Label: kit.Msg("web.investments.bought.remove"), Tone: widgets.ToneDanger, OnSelect: func() {
					p.do.Run(design.RunOpts{
						Do: func(ctx context.Context) (kernel.Receipt, error) {
							return p.area.RemovePurchase(ctx, held.ID, purchase.ID)
						},
						Done: kit.Msg("web.investments.bought.removed"),
					})
				}}}
			}
			rows = append(rows, row)
		}
		if held.Undated != 0 {
			row := design.Row{ID: "undated", Title: many(ctx, "web.investments.bought.count", held.Undated, held.Unit), Detail: i18n.T(ctx, "web.investments.bought.undated")}
			if held.UndatedCost != nil {
				row.Total = total(*held.UndatedCost)
			}
			rows = append(rows, row)
		}
		return rows
	}})
}

func heldKey(long bool) string {
	if long {
		return "web.investments.bought.long"
	}
	return "web.investments.bought.short"
}

func paid(ctx context.Context, now rx.Getter[investments.Holding]) h.Node {
	return h.Fragment(
		says(ctx, func(t *rx.Track) []design.Sentence {
			paid := now(t).Paid
			amount := figure("amount", whole(paid.Year))
			switch {
			case len(paid.Rows) == 0:
				return []design.Sentence{design.Say("web.investments.paid.none")}
			case paid.Tenths != nil:
				return []design.Sentence{design.Say("web.investments.paid.yield", amount, design.Word("percent", tenths(*paid.Tenths)))}
			}
			return []design.Sentence{design.Say("web.investments.paid.year", amount)}
		}),
		h.If(func(t *rx.Track) bool { return len(now(t).Paid.Rows) > 0 }, func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.investments.paid"), Plain: true, Limit: atFirst, Rows: func(t *rx.Track) []design.Row {
				held := now(t)
				rows := make([]design.Row, len(held.Paid.Rows))
				for i, payout := range held.Paid.Rows {
					rows[i] = design.Row{
						ID: payout.TransactionID, Title: design.DayAlone(ctx, payout.Day, held.Today), Total: total(payout.Amount),
						Href: pageOf("/transactions", design.OpenKey, payout.TransactionID),
					}
				}
				return rows
			}})
		}),
	)
}

// remove deletes a holding that was entered by mistake. Undo brings it back.
func (p *page) remove(held investments.Holding) {
	p.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.Remove(ctx, held.ID) },
		Done: kit.Msg("web.investments.one.removed", design.Named("name", held.Name)),
		Then: func(kernel.Receipt) { p.leave(panel{}) },
	})
}
