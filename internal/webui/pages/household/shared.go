// SPDX-License-Identifier: MIT

package household

import (
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// shared is what is to be settled, how it comes about, and everything that was split and paid.
func (p *page) shared(ctx context.Context, now rx.Getter[household.Page]) h.Node {
	settled := func(t *rx.Track) bool { return len(now(t).Balances)+len(now(t).Unclear) == 0 }
	return h.IfElse(settled, func(ctx context.Context) h.Node { return p.nothingSplit(ctx, now) }, func(ctx context.Context) h.Node {
		return design.Beside(ctx,
			func(ctx context.Context) h.Node { return h.Fragment(p.toSettle(ctx, now), addsUp(ctx, now)) },
			func(ctx context.Context) h.Node { return p.entries(ctx, now) })
	})
}

// nothingSplit says how to begin: with a second person, or with a cost.
func (p *page) nothingSplit(_ context.Context, now rx.Getter[household.Page]) h.Node {
	return h.Key(func(t *rx.Track) [2]bool { return [2]bool{now(t).CanSplit, now(t).CanManage} }, func(ctx context.Context, can [2]bool) h.Node {
		start := widgets.EmptyOpts{Title: kit.Msg("web.household.history.empty"), HeadingLevel: 2}
		if now(rx.Untracked()).Opening.Case == household.Alone {
			start.Title, start.Text = kit.Msg("web.household.alone.title"), kit.Msg("web.household.alone.text")
		}
		switch {
		case can[0]:
			split := p.splitAction()
			split.ID, split.Href, split.OnClick = "split-first", "", func() { p.open(panel{openVerb, design.OpenNew, true}) }
			start.Actions = []widgets.Action{split}
		case can[1]:
			start.Actions = []widgets.Action{p.addAction()}
		}
		return design.EmptyState(ctx, start)
	})
}

// toSettle lists the fewest payments that make everyone even, or the costs that stand in the way of
// saying so.
func (p *page) toSettle(_ context.Context, now rx.Getter[household.Page]) h.Node {
	open := func(t *rx.Track) bool { return len(now(t).Payments)+len(now(t).Unclear) > 0 }
	return h.If(open, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.household.settle"), Title: kit.Msg("web.household.settle"), Rows: func(t *rx.Track) []design.Row {
			now := now(t)
			rows := p.debts(ctx, now.Payments, now.CanEdit)
			for _, cost := range now.Unclear {
				rows = append(rows, p.unclear(ctx, cost, now))
			}
			return rows
		}})
	})
}

func (p *page) debts(ctx context.Context, debts []household.Debt, canEdit bool) []design.Row {
	rows := make([]design.Row, len(debts))
	for i, debt := range debts {
		rows[i] = design.Row{ID: debt.ID, Title: pays(ctx, debt), Total: &kernel.Total{Amount: debt.Amount}}
		if canEdit {
			who := pays(ctx, debt)
			rows[i].Actions = []widgets.Action{
				{ID: "paid", Label: kit.Msg("web.household.paid"), Variant: kit.Outline, OnClick: func() { p.markPaid(debt.ID) }},
				{ID: "other", Label: kit.Msg("web.household.other"), Variant: kit.Ghost, OnClick: func() { p.open(panel{verb: payVerb, id: debt.ID}) }},
			}
			rows[i].ActionLabels = []kit.Text{
				kit.Msg("web.household.paid.for", design.Named("who", who)),
				kit.Msg("web.household.other.for", design.Named("who", who)),
			}
		}
	}
	return rows
}

// debtRows are the payments of one person, inside a drawer.
func (p *page) debtRows(ctx context.Context, debts rx.Getter[[]household.Debt], canEdit bool) h.Node {
	return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.household.settle"), Rows: func(t *rx.Track) []design.Row { return p.debts(ctx, debts(t), canEdit) }})
}

func pays(ctx context.Context, debt household.Debt) string {
	return i18n.T(ctx, "web.household.pays", design.Named("from", name(ctx, debt.From)), design.Named("to", name(ctx, debt.To)))
}

func (p *page) markPaid(debtID string) {
	p.do.Run(design.RunOpts{Done: kit.Msg("web.household.paid.done"), Do: func(ctx context.Context) (kernel.Receipt, error) {
		return p.area.Pay(ctx, household.PaymentDraft{DebtID: debtID})
	}})
}

func (p *page) unclear(ctx context.Context, cost household.Entry, now household.Page) design.Row {
	row := design.Row{
		ID: cost.ID, Title: what(ctx, cost), Detail: paidBy(ctx, cost, now),
		Note: i18n.T(ctx, "web.household.unclear"), NoteTone: design.Watch,
	}
	if now.CanEdit {
		row.Actions = []widgets.Action{{ID: "remove", Label: kit.Msg("web.household.remove"), Variant: kit.Outline, OnClick: func() { p.removeEntry(cost, nil) }}}
		row.ActionLabels = []kit.Text{kit.Msg("web.household.remove.for", design.Named("name", row.Title))}
	}
	return row
}

// addsUp shows where each balance comes from. It is closed at first: most people want to know what
// to pay, and only sometimes why.
func addsUp(_ context.Context, now rx.Getter[household.Page]) h.Node {
	open := rx.New(false)
	return h.If(func(t *rx.Track) bool { return len(now(t).Balances) > 0 }, func(ctx context.Context) h.Node {
		return design.Panel(ctx, widgets.PanelOpts{
			Title: kit.Msg("web.household.adds"), HeadingLevel: 2, Collapsible: true, Open: open,
			Body: func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.household.adds"), Rows: func(t *rx.Track) []design.Row {
					balances := now(t).Balances
					rows := make([]design.Row, len(balances))
					for i, balance := range balances {
						rows[i] = balanceRow(ctx, balance)
					}
					return rows
				}})
			},
		})
	})
}

func balanceRow(ctx context.Context, balance household.Balance) design.Row {
	row := design.Row{
		ID: balance.Who.ID + " " + balance.Open.Currency, Title: name(ctx, balance.Who),
		Reading: i18n.T(ctx, "web.household.adds."+string(balance.Standing), i18n.Str("amount", design.AmountText(balance.Open))),
	}
	for _, line := range balance.Lines {
		row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.household.adds."+string(line.Kind), i18n.Str("amount", design.AmountText(line.Amount)))})
	}
	return row
}

// entries lists the costs and payments, a group for each month.
func (p *page) entries(ctx context.Context, now rx.Getter[household.Page]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.household.history"), Title: kit.Msg("web.household.history"), Groups: func(t *rx.Track) []design.Group {
		now := now(t)
		groups := make([]design.Group, len(now.History))
		for i, month := range now.History {
			groups[i] = design.Group{ID: month.First.Format("2006-01"), Title: design.Month(month.First)}
			for _, entry := range month.Entries {
				groups[i].Rows = append(groups[i].Rows, entryRow(ctx, entry, now))
			}
			if now.Older > 0 && i == len(groups)-1 {
				groups[i].More = &widgets.Action{ID: "older", Label: kit.Msg("web.household.more"), Variant: kit.Ghost, OnClick: func() {
					p.history.Update(func(shown int) int { return shown + morePerPress })
				}}
			}
		}
		return groups
	}})
}

func entryRow(ctx context.Context, entry household.Entry, now household.Page) design.Row {
	row := design.Row{ID: entry.ID, Href: "?open=" + url.QueryEscape(entry.ID), Title: what(ctx, entry), Detail: paidBy(ctx, entry, now), Total: &kernel.Total{Amount: entry.Amount}}
	if entry.Kind == household.Payment {
		row.Detail = design.DayAlone(ctx, entry.Day, now.Today)
	}
	if entry.Amount.Currency == "" {
		row.Total, row.Reading, row.Tone = nil, i18n.T(ctx, "web.household.unclear.short"), design.Watch
	}
	return row
}

// what names a cost or a payment.
func what(ctx context.Context, entry household.Entry) string {
	switch {
	case entry.Kind == household.Payment:
		return i18n.T(ctx, "web.household.payment", design.Named("from", name(ctx, entry.From)), design.Named("to", name(ctx, entry.To)))
	case entry.What == "":
		return i18n.T(ctx, "web.household.cost")
	}
	return entry.What
}

func paidBy(ctx context.Context, cost household.Entry, now household.Page) string {
	return i18n.T(ctx, "web.household.cost.by", design.Named("name", name(ctx, cost.From)), i18n.Str("day", design.Day(ctx, cost.Day, now.Today)))
}

// removeEntry removes a cost or a payment at once. Undo brings it back.
func (p *page) removeEntry(entry household.Entry, then func()) {
	p.do.Run(design.RunOpts{
		Done: kit.Msg("web.household." + string(entry.Kind) + ".removed"),
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.RemoveEntry(ctx, entry.ID) },
		Then: func(kernel.Receipt) {
			if then != nil {
				then()
			}
		},
	})
}
