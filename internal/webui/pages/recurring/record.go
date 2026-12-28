// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// subject shows one item, or the minimum payment of a debt, until somebody deletes it.
func (p *page) subject(ctx context.Context, at panel) h.Node {
	last := p.opened.Peek()
	return design.Rewritten(ctx, func(t *rx.Track) string {
		// While another drawer loads, this one stays as it is.
		if now, ok := p.opened.Get(t); ok && now.panel == at {
			text, _ := json.Marshal(now.detail)
			return fmt.Sprint(now.err != nil, p.now(t).CanEdit, p.now(t).Today.Format(time.DateOnly), string(text))
		}
		return ""
	}, func(ctx context.Context) h.Node {
		if now := p.opened.Peek(); now.panel == at {
			last = now
		}
		switch d := last.detail; {
		case last.err != nil:
			return design.Gone(ctx, p.close)
		case d.Minimum:
			return p.minimum(ctx, d)
		default:
			return p.one(ctx, d)
		}
	})
}

// one is an item with what can be done with it.
func (p *page) one(ctx context.Context, d recurring.Detail) h.Node {
	s := p.data.Peek()
	o := design.RecordOpts{
		Answer: rx.Const(standing(ctx, s, d)),
		Sections: []design.Section{
			{Title: kit.Msg("web.recurring.item.ahead"), When: rx.Const(len(d.Ahead) > 0), Body: func(ctx context.Context) h.Node { return coming(ctx, s, d) }},
			{Title: kit.Msg("web.recurring.item.past"), When: rx.Const(len(d.Past) > 0), Body: func(ctx context.Context) h.Node { return p.past(ctx, s, d) }},
			{Title: kit.Msg("web.recurring.item.details"), Body: func(ctx context.Context) h.Node {
				return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: details(ctx, s, d)})
			}},
		},
		Attention: rx.Const(p.noticedOn(ctx, s, d)),
	}
	if d.Payments > 0 {
		o.Actions = append(o.Actions, widgets.Action{ID: "payments", Label: kit.Msg("web.recurring.do.transactions"), Href: transactionsOf(d)})
	}
	if s.CanEdit {
		if d.Bill != nil && d.Bill.Way != "" && d.InUse() {
			main := p.payAction(ctx, *d.Bill)
			o.Main = &main
		}
		o.Actions = append([]widgets.Action{{ID: "record-edit", Label: kit.Msg("web.recurring.do.edit"), OnClick: func() { p.open(panel{editVerb, d.ID}) }}}, o.Actions...)
		o.More = p.itemMenu(ctx, d)
	}
	return design.Record(ctx, o)
}

// transactionsOf is the list of payments joined to this bill by link, booking or match.
func transactionsOf(d recurring.Detail) string {
	return "/transactions?" + url.Values{"bill": {d.ID}, "months": {"all"}}.Encode()
}

func (p *page) noticedOn(ctx context.Context, s sheet, d recurring.Detail) []design.Attention {
	var out []design.Attention
	add := func(id string, text design.Sentence, href string) {
		out = append(out, design.Attention{ID: id, Tone: design.Watch, Text: text, Action: widgets.Action{ID: id + "-review", Label: kit.Msg("web.recurring.act.review"), Href: href}})
	}
	if d.Charging != nil {
		add("charging", design.Say("web.recurring.need.charging", design.Word("name", d.Name), design.Word("amount", design.AmountText(d.Charging.Total.Amount)),
			design.Word("day", onDay(ctx, d.Charging.CancelledOn, s.Today))), panel{openVerb, checkID}.href())
	}
	if d.Price != nil {
		add("price", design.Say("web.recurring.item.dearer", design.Word("new", design.AmountText(d.Price.New)), design.Word("old", design.AmountText(d.Price.Old))), panel{priceVerb, d.ID}.href())
	} else if d.InUse() && s.CanEdit && len(d.Past) > 0 && d.Past[0].Over != nil && d.Past[0].Paid != nil {
		if paid, err := d.Past[0].Paid.AbsChecked(); err == nil && paid.IsPositive() && paid.Currency == d.Amount.Currency {
			price := paid
			out = append(out, design.Attention{
				ID:   "last-paid-higher",
				Tone: design.Watch,
				Text: design.Say("web.recurring.item.lastPaid", design.Word("new", design.AmountText(price)), design.Word("old", size(d.Amount))),
				Action: widgets.Action{
					ID:    "use-last-paid",
					Label: kit.Msg("web.recurring.pay.useFromNow", i18n.Str("amount", design.AmountText(price))),
					OnClick: func() {
						p.do.Run(design.RunOpts{
							Do: func(ctx context.Context) (kernel.Receipt, error) {
								return p.area.AcceptPrice(ctx, recurring.PriceChange{ID: d.ID, Price: price})
							},
							Done: kit.Msg("web.recurring.price.used"),
						})
					},
				},
			})
		}
	}
	if d.Stopped != nil {
		add("stopped", design.Say("web.recurring.item.stopped", design.Word("day", design.Day(ctx, d.Stopped.Last, s.Today))), panel{openVerb, checkID}.href())
	}
	if d.CardOffer != nil {
		add("card-offer", design.Say("web.recurring.item.cardOffer", design.Word("card", d.CardOffer.Card)), panel{openVerb, checkID}.href())
	}
	return out
}

func standing(ctx context.Context, s sheet, d recurring.Detail) []design.Sentence {
	out := []design.Sentence{design.Say("web.recurring.item.says", design.Word("name", d.Name),
		design.Figure("amount", size(d.Amount), design.Plain), design.Word("often", often(ctx, string(d.Cadence), true)))}
	day := func(when time.Time) design.Part { return design.Word("day", onDay(ctx, when, s.Today)) }
	switch {
	case !d.CancelledOn.IsZero():
		out = append(out, design.Say("web.recurring.item.cancelled", day(d.CancelledOn)))
		if d.Charging == nil {
			out = append(out, design.Say("web.recurring.item.quiet"))
		}
	case d.Paused:
		out = append(out, design.Say("web.recurring.item.paused"))
	case d.Waits != "":
		out = append(out, design.Say("web.recurring.item.waits."+string(d.Waits), design.Word("debt", d.Debt)))
	case d.Bill == nil:
	case d.Bill.State == recurring.Overdue:
		out = append(out, design.Say("web.recurring.item.late", day(d.Bill.Day)))
	case d.Kind == recurring.Income:
		out = append(out, design.Say("web.recurring.item.comes", day(d.Bill.Day)))
	default:
		out = append(out, design.Say("web.recurring.item.due", day(d.Bill.Day)))
	}
	return out
}

// dayRow is a due date below the name of its item.
func dayRow(ctx context.Context, s sheet, due recurring.Due) design.Row {
	day := dayFact(ctx, s.Today, due)
	out := design.Row{ID: keyOf(due), Title: day.Text, Total: &kernel.Total{Amount: due.Amount}, Signed: true}
	if !due.MovedFrom.IsZero() {
		out.Facts = append(out.Facts, movedFact(ctx, s.Today, due))
	}
	return out
}

// coming are the next due dates. The first one has its button at the top of the drawer.
func coming(ctx context.Context, s sheet, d recurring.Detail) h.Node {
	rows := make([]design.Row, len(d.Ahead))
	for i, due := range d.Ahead {
		rows[i] = dayRow(ctx, s, due)
	}
	return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.recurring.item.ahead"), Rows: rx.Const(rows)})
}

// past are the last payments, as they were booked.
func (p *page) past(ctx context.Context, s sheet, d recurring.Detail) h.Node {
	rows := make([]design.Row, len(d.Past))
	for i, due := range d.Past {
		row := dayRow(ctx, s, due)
		if due.Paid != nil {
			row.Total = &kernel.Total{Amount: *due.Paid}
		}
		if due.Over != nil {
			row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.recurring.fact.over", i18n.Str("amount", design.AmountText(*due.Over))), Tone: design.Watch})
		}
		if id := due.TransactionID; id != "" {
			row.Href = transaction(id)
			if s.CanEdit && due.Matched {
				row.Menu = []widgets.MenuEntry{{ID: "unmatch", Label: kit.Msg("web.recurring.do.unmatch"), OnSelect: func() {
					p.run(ctx, "web.recurring.did.unmatched", d.Name, func(ctx context.Context) (kernel.Receipt, error) {
						return p.area.Unmatch(ctx, recurring.Match{TransactionID: id, ItemID: due.ItemID, Due: due.Named()})
					})
				}}}
			}
		}
		rows[i] = row
	}
	return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.recurring.item.past"), Rows: rx.Const(rows)})
}

// details are the facts that are set.
func details(ctx context.Context, s sheet, item recurring.Detail) []widgets.Description {
	var out []widgets.Description
	add := func(term, value string) {
		if value != "" {
			out = append(out, widgets.Description{Term: kit.Msg("web.recurring.item." + term), Value: kit.Lit(value)})
		}
	}
	link := func(term, name, path, id string) {
		if name != "" {
			out = append(out, widgets.Description{Term: kit.Msg("web.recurring.item." + term), Content: func(ctx context.Context) h.Node {
				return kit.Link(ctx, kit.LinkOpts{Label: kit.Lit(name), Href: path + "?" + url.Values{design.OpenKey: {id}}.Encode()})
			}})
		}
	}
	income := item.Kind == recurring.Income
	if income {
		link("into", item.Account, "/accounts", item.AccountID)
	} else {
		link("account", item.Account, "/accounts", item.AccountID)
		add("how", i18n.T(ctx, "web.recurring.how."+howOf(item.PostsItself, item.PaidByBiller)))
	}
	if item.CategoryID != "" {
		link("category", item.Category, "/categories", item.CategoryID)
	} else {
		add("category", item.Category)
	}
	for _, budget := range item.Budgets {
		link("budget", budget.Name, "/budgets", budget.ID)
	}
	link("debt", item.Debt, "/debt", item.DebtID)
	add("company", item.Provider)
	link("goal", item.Goal, "/goals", item.GoalID)
	if item.Month != nil && item.Year != nil {
		add("month", size(*item.Month))
		add("year", size(*item.Year))
	}
	if item.Percent > 0 && item.InUse() {
		key := "web.recurring.item.shareOf"
		if income {
			key = "web.recurring.item.shareIn"
		}
		add("share", i18n.T(ctx, key, i18n.Int("percent", item.Percent)))
	}
	if !item.Since.IsZero() {
		add("since", design.DayAlone(ctx, item.Since, s.Today))
	}
	if item.Lowest != nil && !income {
		add("lowest", design.AmountText(*item.Lowest))
	}
	return out
}

// itemMenu is what one does with an item once in a while.
func (p *page) itemMenu(ctx context.Context, item recurring.Detail) []widgets.MenuEntry {
	var out []widgets.MenuEntry
	add := func(id string, do func()) {
		out = append(out, widgets.MenuEntry{ID: id, Label: kit.Msg("web.recurring.do." + id), OnSelect: do})
	}
	if due := item.Bill; due != nil && due.Way != "" && item.InUse() {
		if due.Way == recurring.PayNow {
			add("record", func() { p.askPayment(*due) })
		}
		if due.BillID != "" {
			add("already", func() { p.markPaid(ctx, *due) })
		}
		out = append(out, p.moveEntries(ctx, *due)...)
	}
	if item.Paused {
		add("resume", func() { p.pause(ctx, item.ID, item.Name, false) })
	} else {
		add("pause", func() { p.pause(ctx, item.ID, item.Name, true) })
	}
	switch {
	case !item.CancelledOn.IsZero():
		add("uncancel", func() { p.uncancel(ctx, item.Name) })
	case item.Kind == recurring.Subscription:
		add("cancel", func() { p.cancel(ctx, item.Name) })
	case item.Kind == recurring.Commitment:
		add("subscription", func() {
			p.run(ctx, "web.recurring.did.subscription", item.Name, func(ctx context.Context) (kernel.Receipt, error) { return p.area.Confirm(ctx, item.Name) })
		})
	}
	if item.Kind != recurring.Income {
		add("call", func() { p.rc.Navigate(todo(ctx, "web.recurring.todo.call", item.Name)) })
	}
	add("remove", func() {
		p.run(ctx, "web.recurring.did.removed", item.Name, func(ctx context.Context) (kernel.Receipt, error) { return p.area.Remove(ctx, item.ID) })
		p.close()
	})
	return out
}

// minimum is the minimum payment of a debt that has no item of its own.
func (p *page) minimum(ctx context.Context, d recurring.Detail) h.Node {
	s := p.data.Peek()
	o := design.RecordOpts{
		Sections: []design.Section{{Title: kit.Msg("web.recurring.item.ahead"), When: rx.Const(len(d.Ahead) > 0),
			Body: func(ctx context.Context) h.Node { return coming(ctx, s, d) }}},
		Actions: []widgets.Action{{ID: "account", Label: kit.Msg("web.recurring.item.openAccount"), Href: "/accounts?" + url.Values{design.OpenKey: {d.ID}}.Encode()}},
	}
	if due := d.Bill; due != nil {
		o.Answer = rx.Const([]design.Sentence{design.Say("web.recurring.item.minimum", design.Figure("amount", size(due.Amount), design.Plain),
			design.Word("debt", due.Name), design.Word("day", design.Day(ctx, due.Day, s.Today)))})
		if s.CanEdit {
			main := p.payAction(ctx, *due)
			o.Main = &main
			o.More = []widgets.MenuEntry{{ID: "already", Label: kit.Msg("web.recurring.do.already"), OnSelect: func() { p.markPaid(ctx, *due) }}}
		}
	}
	return design.Record(ctx, o)
}

// transferTo is the form that moves money to a debt, with an optional prefilled amount.
func transferTo(debtID string, amount ...money.Money) string {
	values := url.Values{design.OpenKey: {"transfer"}, "to": {debtID}}
	if len(amount) > 0 {
		if abs := amount[0].Abs(); abs.IsPositive() {
			values.Set("amount", money.FormatMinor(abs.Amount, currency.Decimals(abs.Currency)))
		}
	}
	return "/accounts?" + values.Encode()
}
