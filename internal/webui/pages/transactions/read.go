// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"context"
	"net/url"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// following shows the open transaction and keeps up with its changes. While the drawer closes it still
// shows the transaction.
func (p *ledger) following(ctx context.Context, first record) h.Node {
	now := p.opened.Follow(ctx, func(r record) bool { return r.panel == first.panel && r.err == nil })
	shown := func(t *rx.Track) transactions.Details { return now(t).Details }
	// What can be done depends on what it is: a transfer has other buttons than a payment.
	return design.Rewritten(ctx, func(t *rx.Track) string {
		return detailsKey(shown(t))
	}, func(ctx context.Context) h.Node { return p.reading(ctx, shown) })
}

func (p *ledger) reading(ctx context.Context, now rx.Getter[transactions.Details]) h.Node {
	d := now(rx.Untracked())
	section := func(title string, there bool, body func(context.Context) h.Node) design.Section {
		return design.Section{Title: kit.Msg("web.transactions.sec." + title), When: rx.Const(there), Body: body}
	}
	o := design.RecordOpts{
		Answer:    func(t *rx.Track) []design.Sentence { return p.standing(ctx, now(t)) },
		Attention: func(t *rx.Track) []design.Attention { return p.troubles(now(t)) },
		Sections: []design.Section{
			section("details", true, func(ctx context.Context) h.Node {
				return design.Facts(ctx, details(ctx, d))
			}),
			section("parts", len(d.Lines) > 0, func(ctx context.Context) h.Node { return parts(ctx, d) }),
			section("other", d.OtherSide != nil, func(ctx context.Context) h.Node { return p.otherSide(ctx, d) }),
			{
				Title:  kit.Msg("web.transactions.sec." + earlierTitle(d)),
				Action: p.earlierAction(d),
				When:   rx.Const(d.Usual != nil || d.Similar != nil),
				Body:   func(ctx context.Context) h.Node { return p.earlier(ctx, d) },
			},
			section("belongs", len(d.Belongs) > 0, func(ctx context.Context) h.Node { return p.belongs(ctx, d) }),
			section("receipts", len(d.Receipts) > 0 || p.takesReceipts(d), func(ctx context.Context) h.Node { return p.receipts(ctx, d) }),
		},
	}
	if d.CanEdit {
		o.Main = &widgets.Action{ID: "record-edit", Label: kit.Msg("web.transactions.do.edit"), OnClick: func() { p.open(panel{editVerb, d.ID}) }}
		hasCategory := d.CanCategorize && !needsCategory(d.Row) // or the notice above asks for it
		if hasCategory {
			o.Actions = append(o.Actions, widgets.Action{ID: "record-category", Label: kit.Msg("web.transactions.do.category"), OnClick: func() { p.open(panel{fileVerb, d.ID}) }})
		} else if d.CanSplit {
			o.Actions = append(o.Actions, widgets.Action{ID: "record-split", Label: kit.Msg("web.transactions.do.split"), OnClick: func() { p.open(panel{splitVerb, d.ID}) }})
		}
		o.More = p.rarely(ctx, d, hasCategory && d.CanSplit)
	}
	return design.Record(ctx, o)
}

// standing says what happened, in one sentence, and what came back of it.
func (p *ledger) standing(ctx context.Context, d transactions.Details) []design.Sentence {
	amount := design.Figure("amount", design.AmountText(d.Amount.Abs()), design.Plain)
	day := design.Word("day", design.OnDay(ctx, d.Day, d.Today))
	payee, account := design.Word("payee", titleOf(ctx, d.Row)), design.Word("account", d.Account)
	when := ""
	if d.Day.After(d.Today) {
		when = ".ahead" // it has not happened yet
	}
	var out []design.Sentence
	switch {
	case d.Flow == transactions.Moved && arrived(d):
		out = append(out, design.Say("web.transactions.is.moved"+when, amount, design.Word("account", d.Other), design.Word("other", d.Account), day))
	case d.Flow == transactions.Moved && d.Other != "":
		out = append(out, design.Say("web.transactions.is.moved"+when, amount, account, design.Word("other", d.Other), day))
	case d.Flow == transactions.Moved:
		out = append(out, design.Say("web.transactions.is.unmatched", amount, account, day))
	case d.Flow == transactions.Correction:
		out = append(out, design.Say("web.transactions.is.correction", amount, account, day))
	case d.Flow == transactions.In:
		amount.Tone = design.Good
		out = append(out, design.Say("web.transactions.is.in"+when, amount, payee, day))
	default:
		amount.Tone = design.Bad
		out = append(out, design.Say("web.transactions.is.out"+when, amount, payee, day))
	}
	if d.Back != nil {
		out = append(out, design.Say("web.transactions.is.back."+string(d.Flow), design.Figure("back", design.AmountText(*d.Back), design.Good)))
	} else if d.MoneyBack {
		out = append(out, design.Say("web.transactions.is.moneyBack"))
	}
	if d.LeftOut {
		out = append(out, design.Say("web.transactions.is.left"))
	}
	return out
}

func (p *ledger) troubles(d transactions.Details) []design.Attention {
	var out []design.Attention
	add := func(id string, do widgets.Action) {
		do.ID, do.Label = id, kit.Msg("web.transactions.is."+id+".do")
		// The page behind the drawer has notices of its own, by the same names.
		out = append(out, design.Attention{ID: "is-" + id, Tone: design.Watch, Text: design.Say("web.transactions.is." + id), Action: do})
	}
	if d.CanEdit && d.CanCategorize && needsCategory(d.Row) {
		add("waiting", widgets.Action{OnClick: func() { p.open(panel{fileVerb, d.ID}) }})
	}
	if d.CanEdit && partNeedsCategory(d.Row) {
		add("part", widgets.Action{OnClick: func() { p.open(panel{splitVerb, d.ID}) }})
	}
	if even, needed := p.evening(d.ID, d.Loose, d.Excess); d.CanEdit && needed {
		by, says := d.Loose, "web.transactions.is.short"
		if by == nil {
			by, says = d.Excess, "web.transactions.is.over"
		}
		out = append(out, design.Attention{ID: even.ID, Tone: design.Watch, Text: design.Say(says, design.Figure("amount", design.FullAmount(*by), design.Watch)), Action: even})
	}
	if d.CanEdit && d.Unpaired {
		add("unpaired", widgets.Action{OnClick: func() { p.open(panel{transferVerb, d.ID}) }})
	}
	if d.Twice {
		add("twice", widgets.Action{Href: "/duplicates?open=" + url.QueryEscape(d.ID)})
	}
	return out
}

// rarely are the things people seldom do with a transaction, divided into four groups: filing,
// shape, reuse, and record. Empty groups draw no separator.
func (p *ledger) rarely(ctx context.Context, d transactions.Details, includeSplit bool) []widgets.MenuEntry {
	entry := func(id string, do func()) widgets.MenuEntry {
		return widgets.MenuEntry{ID: id, Label: kit.Msg("web.transactions.do." + id), OnSelect: do}
	}
	leave := func(id, href string) widgets.MenuEntry { return entry(id, func() { p.rc.Navigate(href) }) }
	at := url.QueryEscape(d.ID)
	var filing, shape, reuse []widgets.MenuEntry
	if d.CanAccept {
		filing = append(filing, entry("right", func() { p.accept(ctx, d.Ref) }))
	}
	if d.CanUnfile {
		filing = append(filing, entry("unfile", func() {
			p.queueRefs("unfile", i18n.T(ctx, "web.transactions.did.unfile"), []transactions.Ref{d.Ref}, func(ctx context.Context) (kernel.Receipt, error) {
				return p.area.Unfile(ctx, []transactions.Ref{d.Ref})
			})
		}))
	}
	if d.CanCategorize {
		filing = append(filing, leave("rule", "/rules?open=new&transaction="+at))
	}
	if includeSplit {
		shape = append(shape, entry("split", func() { p.open(panel{splitVerb, d.ID}) }))
	}
	if shared := sharedCostID(d); shared != "" {
		shape = append(shape, leave("viewShared", "/household?open="+url.QueryEscape(shared)))
	} else if d.Row.Amount.IsNegative() && d.Flow != transactions.Correction {
		shape = append(shape, entry("splitHousehold", func() { p.rc.Navigate(splitHouseholdHref(ctx, d)) }))
	}
	switch {
	case d.CanTransfer:
		shape = append(shape, entry("transfer", func() { p.open(panel{transferVerb, d.ID}) }))
	case d.CanEndTransfer:
		shape = append(shape, entry("payment", func() {
			p.run(ctx, "web.transactions.did.payment", func(ctx context.Context) (kernel.Receipt, error) { return p.area.EndTransfer(ctx, d.Ref) })
		}))
	}
	shape = append(shape, entry("link", func() { p.open(panel{linkVerb, d.ID}) }))
	if d.Flow == transactions.In && d.Back == nil {
		shape = append(shape, widgets.MenuEntry{
			ID: "money-back", Label: kit.Msg("web.transactions.do.moneyBack"), Checked: rx.Const(d.MoneyBack),
			OnSelect: func() { p.setMoneyBack(ctx, d.Ref, !d.MoneyBack) },
		})
	}
	if d.CanToggleAdjustment {
		shape = append(shape, widgets.MenuEntry{
			ID: "adjustment", Label: kit.Msg("web.transactions.do.adjustment"), Checked: rx.Const(d.Flow == transactions.Correction),
			OnSelect: func() { p.setAdjustment(ctx, d.Ref, d.Flow != transactions.Correction) },
		})
	}
	if d.Flow != transactions.Correction {
		shape = append(shape, widgets.MenuEntry{ID: "leave", Label: kit.Msg("web.transactions.do.leave"), Checked: rx.Const(d.LeftOut), OnSelect: func() { p.leaveOut(ctx, d.Ref, !d.LeftOut) }})
		if payment(d.Row) && !hasBillLink(d) {
			reuse = append(reuse, entry("makeBill", func() { p.rc.Navigate(makeBillHref(ctx, d)) }))
		}
		if d.CanMakeTemplate {
			reuse = append(reuse, entry("template", func() {
				id := kernel.NewID()
				p.run(ctx, "web.transactions.did.template", func(ctx context.Context) (kernel.Receipt, error) { return p.area.SaveTemplate(ctx, id, d.ID) })
			}))
		}
	}
	if d.BankText != "" {
		reuse = append(reuse, entry("rename", func() { p.rc.Navigate("/rules?view=names&open=new&text=" + url.QueryEscape(d.BankText)) }))
	}
	reuse = append(reuse, leave("todo", "/todo?open=new&transaction="+at))
	delEntry := entry("delete", func() { p.removeOpen(ctx, d.Ref, false) })
	if d.OtherSide != nil {
		delEntry = widgets.MenuEntry{ID: "delete", Label: kit.Msg("web.transactions.do.deleteTransfer"), OnSelect: func() { p.removeOpen(ctx, d.Ref, true) }}
	}
	record := []widgets.MenuEntry{leave("history", "/activity?transaction="+at), delEntry}
	return joinMenuGroups(filing, shape, reuse, record)
}

func joinMenuGroups(groups ...[]widgets.MenuEntry) []widgets.MenuEntry {
	var out []widgets.MenuEntry
	for _, group := range groups {
		if len(group) == 0 {
			continue
		}
		if len(out) > 0 {
			out = append(out, widgets.MenuEntry{Separator: true})
		}
		out = append(out, group...)
	}
	return out
}

func sharedCostID(d transactions.Details) string {
	for _, b := range d.Belongs {
		if b.Kind == transactions.LinkShared && b.RecordID != "" {
			return b.RecordID
		}
	}
	return ""
}

func splitHouseholdHref(ctx context.Context, d transactions.Details) string {
	abs := d.Amount.Abs()
	values := url.Values{
		"view":        {"split"},
		"open":        {design.OpenNew},
		"transaction": {d.ID},
		"title":       {titleOf(ctx, d.Row)},
		"amount":      {money.FormatMinor(abs.Amount, currency.Decimals(abs.Currency))},
		"currency":    {abs.Currency},
		"day":         {d.Day.Format(time.DateOnly)},
	}
	if d.AccountOwnerID != "" {
		values.Set("payer", d.AccountOwnerID)
	}
	return "/household?" + values.Encode()
}

func hasBillLink(d transactions.Details) bool {
	if d.HasBill {
		return true
	}
	for _, b := range d.Belongs {
		if b.Kind == transactions.LinkBill {
			return true
		}
	}
	return false
}

func makeBillHref(ctx context.Context, d transactions.Details) string {
	abs := d.Amount.Abs()
	way := "out"
	if d.Flow == transactions.In {
		way = "in"
	}
	values := url.Values{
		"open":          {design.OpenNew},
		"startTitle":    {titleOf(ctx, d.Row)},
		"startAmount":   {money.FormatMinor(abs.Amount, currency.Decimals(abs.Currency))},
		"startCurrency": {abs.Currency},
		"startWay":      {way},
		"startPaidWith": {d.ID},
	}
	if !d.NextBillDay.IsZero() {
		values.Set("startDay", d.NextBillDay.Format(time.DateOnly))
	}
	if d.AccountID != "" {
		values.Set("startAccount", d.AccountID)
	}
	if d.CategoryID != "" {
		values.Set("startCategory", d.CategoryID)
	}
	return "/recurring?" + values.Encode()
}

// details are the facts that are set.
func details(ctx context.Context, d transactions.Details) []design.FactItem {
	var out []design.FactItem
	add := func(term, value string) {
		if value != "" {
			out = append(out, design.FactItem{Term: kit.Msg("web.transactions." + term), Value: value})
		}
	}
	link := func(term, text, href string) {
		out = append(out, design.FactItem{Term: kit.Msg("web.transactions." + term), Value: text, Href: href})
	}
	if d.Flow != transactions.Moved {
		if cat := categoryOf(ctx, d.Row); cat != "" {
			item := design.FactItem{Term: kit.Msg("web.transactions.category"), Value: cat, Sign: iconOf(d.Row)}
			if d.CategoryID != "" {
				item.Href = "/categories?open=" + url.QueryEscape(d.CategoryID)
			}
			out = append(out, item)
		}
	}
	if d.RuleID != "" {
		link("d.rule", i18n.T(ctx, "web.transactions.d.rule.show"), "/rules?open="+url.QueryEscape(d.RuleID))
	}
	if d.ByItself {
		add("d.itself", i18n.T(ctx, "web.transactions.d.itself.show"))
	}
	link("account", d.Account, "/accounts?open="+url.QueryEscape(d.AccountID))
	if len(d.Members) > 0 || d.ForHousehold {
		values := make([]design.FactValue, 0, len(d.Members)+1)
		for i, name := range d.Members {
			val := design.FactValue{Text: name}
			if i < len(d.MemberIDs) && d.MemberIDs[i] != "" {
				val.Href = "/transactions?member=" + url.QueryEscape(d.MemberIDs[i]) + "&months=all"
			}
			values = append(values, val)
		}
		if d.ForHousehold {
			values = append(values, design.FactValue{Text: i18n.T(ctx, "web.transactions.member.household")})
		}
		out = append(out, design.FactItem{Term: kit.Msg("web.transactions.member"), Values: values})
	}
	if len(d.Tags) > 0 {
		values := make([]design.FactValue, len(d.Tags))
		for i, tag := range d.Tags {
			values[i] = design.FactValue{Text: tag, Href: "/transactions?tag=" + url.QueryEscape(design.JoinWord([]string{tag})) + "&months=all"}
		}
		out = append(out, design.FactItem{Term: kit.Msg("web.transactions.form.tags"), Values: values})
	}
	add("form.note", d.Note)
	if d.ImportID != "" || d.Source == transactions.SourceImported {
		add("d.bank", d.BankText)
	} else {
		add("d.text", d.BankText)
	}
	add("source", sourceSays(ctx, d))
	if d.ImportID != "" {
		link("d.file", cmp.Or(d.ImportName, i18n.T(ctx, "web.transactions.d.file.show")), "/documents?open="+url.QueryEscape(d.ImportID))
	}
	add("d.readBy", d.ReadBy)
	if d.Cleared {
		add("form.cleared", i18n.T(ctx, "web.transactions.yes"))
	}
	if !d.MatchedOn.IsZero() {
		add("d.statement", i18n.T(ctx, "web.transactions.d.matched", i18n.Str("day", design.DaySaid(d.MatchedOn, design.DayFull))))
	}
	for _, field := range d.Fields {
		if value := design.OwnValue(ctx, string(field.Type), d.Custom[field.Key], d.Today); value != "" {
			out = append(out, design.FactItem{Term: kit.Lit(field.Label), Value: value})
		}
	}
	return out
}

// sourceSays is how a transaction got here: by hand, from which kind of file, and whether Smart+ read it.
func sourceSays(ctx context.Context, d transactions.Details) string {
	switch {
	case d.Flow == transactions.Correction:
		return i18n.T(ctx, "web.transactions.d.correction")
	case d.Source == transactions.SourceManual && d.ImportID != "":
		return i18n.T(ctx, "web.transactions.d.missing")
	case d.ImportID != "" && d.ReadBy != "":
		return i18n.T(ctx, "web.transactions.d.smart."+string(cmp.Or(d.ImportForm, "file")))
	case d.ImportID != "":
		return i18n.T(ctx, "web.transactions.d.form."+string(cmp.Or(d.ImportForm, "file")))
	case d.AgreedBy != "": // The assistant only proposes. Who said yes is what people want to know later.
		return i18n.T(ctx, "web.transactions.d.agreed", design.Named("name", d.AgreedBy))
	case d.Source != "":
		return i18n.T(ctx, "web.transactions.source."+string(d.Source))
	}
	return ""
}
