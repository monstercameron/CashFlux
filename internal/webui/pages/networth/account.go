// SPDX-License-Identifier: MIT

package networth

import (
	"context"
	"fmt"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func find(accounts []networth.Account, id string) (networth.Account, bool) {
	for _, account := range accounts {
		if account.ID == id {
			return account, true
		}
	}
	return networth.Account{}, false
}

// shown is an account with what its drawer needs to know about the page.
type shown struct {
	networth.Account
	there, canEdit bool
	// part is a chosen stretch, and moved the account as it was in it. Both are nil without one, and
	// moved also when the account did not change in it.
	part  *shownChange
	moved *networth.Account
}

// account says what is in one account and how it got there.
func (w *worth) account(ctx context.Context, page rx.Getter[networth.Page], id string, close func()) h.Node {
	return h.Key(func(t *rx.Track) string {
		return fmt.Sprint(find(page(t).Accounts, id)) + fmt.Sprint(w.askedDays(t), w.change(t).Movers)
	}, func(ctx context.Context, _ string) h.Node {
		p, c := page(rx.Untracked()), w.change(rx.Untracked())
		a := shown{canEdit: p.CanEdit}
		if a.Account, a.there = find(p.Accounts, id); !a.there {
			return design.Gone(ctx, close)
		}
		if c.part {
			a.part = &c
			if moved, ok := find(c.Movers, id); ok {
				a.moved = &moved
			}
		}
		var sections []design.Section
		if a.LeftOut == "" && (a.part == nil || a.moved != nil) {
			sections = append(sections, design.Section{Title: kit.Msg("web.networth.account.path"), Body: func(ctx context.Context) h.Node { return path(ctx, p, c, a) }})
		}
		sections = append(sections, design.Section{Title: kit.Msg("web.networth.account.about"), Body: func(ctx context.Context) h.Node { return about(ctx, p, a.Account) }})
		return design.Record(ctx, design.RecordOpts{Answer: rx.Const(holds(p, a)), Actions: accountActions(c, a), Close: close, Sections: sections})
	})
}

func accountActions(c shownChange, a shown) []widgets.Action {
	open := widgets.Action{ID: "account", Label: kit.Msg("web.networth.account.open"), Href: accountsPage + openAddress(a.ID)}
	switch {
	case a.LeftOut == networth.NoRate && a.canEdit:
		return []widgets.Action{{ID: "rate", Label: kit.Msg("web.networth.counts.rate"), Href: currencyRates}, open}
	case a.LeftOut == "":
		return []widgets.Action{{ID: "transactions", Label: kit.Msg("web.networth.transactions"), Href: transactions(c, a.ID)}, open}
	}
	return []widgets.Action{open}
}

// holds is the answer about an account: what is in it, and how that compares with the day the time
// shown begins. An account that is in no figure says so instead.
func holds(p networth.Page, a shown) []design.Sentence {
	key := "web.networth.account."
	if a.Owed {
		key += "owes."
	}
	if a.LeftOut != "" {
		return []design.Sentence{
			design.Say(key+"now", design.Figure("amount", design.AmountText(a.Held), design.Plain)),
			design.Say("web.networth.account."+string(a.LeftOut), design.Word("currency", a.Held.Currency)),
		}
	}
	turned := turn(p, a.Account)
	if a.part != nil {
		turned = "now" // the picture is about another time than this page opens with
	}
	return []design.Sentence{design.Say(key+turned, design.Figure("amount", whole(a.Worth), design.Plain),
		design.Word("change", size(a.Move)), design.Word("before", size(a.Start)), design.Word("day", opened(p)))}
}

// turn says how an account changed, as the last word of a copy key. Up is more of what it is now,
// so a debt that grew went up. One that was on the other side before has crossed over.
func turn(p networth.Page, a networth.Account) string {
	switch {
	case p.Answer.Way == networth.Started:
		return "now"
	case a.Move.IsZero():
		return "same"
	case !a.Start.IsZero() && a.Start.IsNegative() != a.Owed:
		return "crossed"
	case a.Move.IsNegative() == a.Owed:
		return "up"
	}
	return "down"
}

// moved is the line below an account in a list.
func moved(ctx context.Context, p networth.Page, a networth.Account) string {
	turned := turn(p, a)
	if turned == "now" || turned == "same" {
		return ""
	}
	return i18n.T(ctx, "web.networth.move."+turned, i18n.Str("amount", size(a.Move)), i18n.Str("day", opened(p)))
}

// path leads from the first balance to the present one. Its lines add up, so money owed is negative.
// What did not move it has no line.
func path(ctx context.Context, p networth.Page, c shownChange, a shown) h.Node {
	from, to := date(c.From, p.Today), kit.Msg("web.networth.account.today")
	if a.moved != nil {
		a.Account, to = *a.moved, kit.Msg("web.networth.account.start", i18n.Str("day", date(c.To, p.Today)))
	}
	line := func(term kit.Text, amount money.Money, signed bool) widgets.Description {
		return widgets.Description{Term: term, Content: func(ctx context.Context) h.Node {
			return design.Amount(ctx, design.AmountOpts{Value: amount, Signed: signed})
		}}
	}
	items := []widgets.Description{line(kit.Msg("web.networth.account.start", i18n.Str("day", from)), a.Start, false)}
	if !a.Flow.IsZero() {
		items = append(items, line(kit.Msg("web.networth.account.flow"), a.Flow, true))
	}
	if !a.Adjusted.IsZero() {
		items = append(items, line(kit.Msg("web.networth.account.values"), a.Adjusted, true))
	}
	return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: append(items, line(to, a.End, false))})
}

// about says how far the balance can be trusted.
func about(ctx context.Context, p networth.Page, a networth.Account) h.Node {
	line := func(key, value string) widgets.Description {
		return widgets.Description{Term: kit.Msg(key), Value: kit.Lit(value)}
	}
	checked, source := i18n.T(ctx, "web.networth.account.never"), i18n.T(ctx, "web.networth.account.counted")
	if !a.Checked.IsZero() {
		checked = alone(ctx, a.Checked, p.Today)
	}
	if a.Stated {
		source = i18n.T(ctx, "web.networth.account.typed")
	}
	items := []widgets.Description{line("web.networth.account.checked", checked)}
	if a.LeftOut == "" {
		items = append(items, line("web.networth.account.source", source))
		if a.Held.Currency != a.Worth.Currency {
			items = append(items, widgets.Description{Term: kit.Msg("web.networth.account.held", i18n.Str("currency", a.Held.Currency)), Value: kit.Lit(design.AmountText(a.Held))})
		}
	}
	return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: items})
}
