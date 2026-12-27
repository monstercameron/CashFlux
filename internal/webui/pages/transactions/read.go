// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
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

// following shows the open transaction and keeps up with its changes, until somebody deletes it.
// While the drawer closes it still shows the transaction.
func (p *ledger) following(ctx context.Context, first record) h.Node {
	now, gone := rx.NewEqual(first, func(_, _ record) bool { return false }), rx.New(false)
	synced := false
	rx.WatchSync(ctx, func(t *rx.Track) {
		loaded, _ := p.opened.Get(t)
		if !synced {
			synced = true
			return
		}
		switch {
		case loaded.panel != first.panel:
		case loaded.err == nil:
			now.Set(loaded)
			gone.Set(false)
		default:
			gone.Set(errors.Is(loaded.err, kernel.ErrNotFound))
		}
	})
	shown := func(t *rx.Track) transactions.Details { return now.Get(t).Details }
	return h.IfElse(gone.Get, func(ctx context.Context) h.Node { return design.Gone(ctx, p.close) }, func(ctx context.Context) h.Node {
		// What can be done depends on what it is: a transfer has other buttons than a payment.
		return h.Key(func(t *rx.Track) string {
			return detailsKey(shown(t))
		}, func(ctx context.Context, _ string) h.Node { return p.reading(ctx, shown) })
	})
}

type keyWriter struct{ strings.Builder }

func (w *keyWriter) str(s string) {
	w.WriteString(strconv.Itoa(len(s)))
	w.WriteByte(':')
	w.WriteString(s)
	w.WriteByte('|')
}

func (w *keyWriter) num(n int64) {
	w.WriteString(strconv.FormatInt(n, 10))
	w.WriteByte('|')
}

func (w *keyWriter) flag(b bool) {
	if b {
		w.WriteByte('1')
	} else {
		w.WriteByte('0')
	}
}

func (w *keyWriter) money(m money.Money) { w.num(m.Amount); w.str(m.Currency) }

func (w *keyWriter) optMoney(m *money.Money) {
	w.flag(m != nil)
	if m != nil {
		w.money(*m)
	}
}

func (w *keyWriter) writeRow(r transactions.Row) {
	w.str(r.ID)
	w.str(string(r.Stamp))
	w.str(r.Payee)
	w.num(r.Day.UnixNano())
	w.money(r.Amount)
	w.optMoney(r.Of)
	w.optMoney(r.Back)
	w.str(string(r.Flow))
	w.str(r.CategoryID)
	w.str(r.Category)
	w.str(r.CategoryIcon)
	w.num(int64(r.Parts))
	w.optMoney(r.Loose)
	w.optMoney(r.Excess)
	w.str(r.AccountID)
	w.str(r.Account)
	w.str(r.Other)
	w.flag(r.Arrives)
	w.num(int64(len(r.Members)))
	for _, m := range r.Members {
		w.str(m)
	}
	w.flag(r.ForOthers)
	w.str(string(r.Mark))
	w.num(int64(r.Times))
	w.str(r.Matched)
	w.flag(r.Cleared)
	w.flag(r.LeftOut)
	w.flag(r.NoCategory)
	w.flag(r.ByItself)
	w.flag(r.Waiting)
	w.flag(r.Suggested != nil)
	if r.Suggested != nil {
		w.str(r.Suggested.CategoryID)
		w.str(r.Suggested.Category)
		w.str(string(r.Suggested.Why))
		w.num(int64(r.Suggested.Count))
		w.str(r.Suggested.Text)
		w.flag(r.Suggested.Sure)
	}
	w.flag(r.CanCategorize)
	w.flag(r.CanAccept)
	w.flag(r.CanUnfile)
	w.flag(r.CanEndTransfer)
	w.flag(r.CanMakeTemplate)
	w.optMoney(r.Balance)
}

// detailsKey formats a transaction's read-drawer state using value semantics so
// freshly allocated pointer fields on an unchanged re-read keep the same key.
func detailsKey(d transactions.Details) string {
	var w keyWriter
	w.Grow(256)
	w.writeRow(d.Row)
	w.str(d.AccountOwnerID)
	w.str(d.Note)
	w.num(int64(len(d.Tags)))
	for _, tag := range d.Tags {
		w.str(tag)
	}
	w.num(int64(len(d.Belongs)))
	for _, b := range d.Belongs {
		w.str(string(b.Kind))
		w.str(b.RecordID)
		w.str(b.Name)
		w.num(b.Due.UnixNano())
		w.optMoney(b.Amount)
		w.flag(b.CanUnlink)
	}
	w.num(int64(len(d.Receipts)))
	for _, r := range d.Receipts {
		w.str(r.FileID)
		w.str(r.Name)
		w.str(r.MIME)
	}
	w.num(int64(len(d.Lines)))
	for _, l := range d.Lines {
		w.str(l.ID)
		w.str(l.CategoryID)
		w.str(l.Category)
		w.str(l.MemberID)
		w.str(l.Member)
		w.money(l.Amount)
	}
	w.flag(d.Unpaired)
	w.flag(d.CanTransfer)
	w.flag(d.Usual != nil)
	if d.Usual != nil {
		w.money(d.Usual.Low)
		w.money(d.Usual.High)
		w.num(int64(d.Usual.Count))
		w.money(d.Usual.Total)
	}
	w.flag(d.Similar != nil && d.Similar.ByShop)
	return w.String()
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

// onDay writes a day for the middle of a sentence: "yesterday", "on Friday", "on Dec 5".
func onDay(ctx context.Context, day, today time.Time) string {
	text := design.Day(ctx, day, today)
	if day.Sub(today).Abs() <= 24*time.Hour {
		return text
	}
	return i18n.T(ctx, "web.transactions.on", i18n.Str("day", text))
}

// standing says what happened, in one sentence, and what came back of it.
func (p *ledger) standing(ctx context.Context, d transactions.Details) []design.Sentence {
	amount := design.Figure("amount", design.AmountText(d.Amount.Abs()), design.Plain)
	day := design.Word("day", onDay(ctx, d.Day, d.Today))
	payee, account := design.Word("payee", titleOf(ctx, d.Row)), design.Word("account", d.Account)
	var out []design.Sentence
	switch {
	case d.Flow == transactions.Moved && arrived(d):
		out = append(out, design.Say("web.transactions.is.moved", amount, design.Word("account", d.Other), design.Word("other", d.Account), day))
	case d.Flow == transactions.Moved && d.Other != "":
		out = append(out, design.Say("web.transactions.is.moved", amount, account, design.Word("other", d.Other), day))
	case d.Flow == transactions.Moved:
		out = append(out, design.Say("web.transactions.is.unmatched", amount, account, day))
	case d.Flow == transactions.Correction:
		out = append(out, design.Say("web.transactions.is.correction", amount, account, day))
	case d.Flow == transactions.In:
		amount.Tone = design.Good
		out = append(out, design.Say("web.transactions.is.in", amount, payee, day))
	default:
		out = append(out, design.Say("web.transactions.is.out", amount, payee, day))
	}
	if d.Back != nil {
		out = append(out, design.Say("web.transactions.is.back."+string(d.Flow), design.Figure("back", design.AmountText(*d.Back), design.Good)))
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

// rarely are the things people seldom do with a transaction. When Split does not fit beside Edit
// and Change category, it stands first in this menu.
func (p *ledger) rarely(ctx context.Context, d transactions.Details, includeSplit bool) []widgets.MenuEntry {
	entry := func(id string, do func()) widgets.MenuEntry {
		return widgets.MenuEntry{ID: id, Label: kit.Msg("web.transactions.do." + id), OnSelect: do}
	}
	leave := func(id, href string) widgets.MenuEntry { return entry(id, func() { p.rc.Navigate(href) }) }
	at := url.QueryEscape(d.ID)
	var out []widgets.MenuEntry
	if includeSplit {
		out = append(out, entry("split", func() { p.open(panel{splitVerb, d.ID}) }))
	}
	if d.CanAccept {
		out = append(out, entry("right", func() { p.accept(ctx, d.Ref) }))
	}
	if d.CanUnfile {
		out = append(out, entry("unfile", func() {
			p.queue(i18n.T(ctx, "web.transactions.did.unfile"), func(ctx context.Context) (kernel.Receipt, error) {
				return p.area.Unfile(ctx, []transactions.Ref{d.Ref})
			})
		}))
	}
	switch {
	case d.CanTransfer:
		out = append(out, entry("transfer", func() { p.open(panel{transferVerb, d.ID}) }))
	case d.CanEndTransfer:
		out = append(out, entry("payment", func() {
			p.run(ctx, "web.transactions.did.payment", func(ctx context.Context) (kernel.Receipt, error) { return p.area.EndTransfer(ctx, d.Ref) })
		}))
	}
	out = append(out, entry("link", func() { p.open(panel{linkVerb, d.ID}) }),
		widgets.MenuEntry{ID: "leave", Label: kit.Msg("web.transactions.do.leave"), Checked: rx.Const(d.LeftOut), OnSelect: func() { p.leaveOut(ctx, d.Ref, !d.LeftOut) }})
	if d.CanCategorize {
		out = append(out, leave("rule", "/rules?open=new&transaction="+at))
	}
	if d.BankText != "" {
		out = append(out, entry("rename", func() { p.rc.Navigate("/rules?view=names&open=new&text=" + url.QueryEscape(d.BankText)) }))
	}
	out = append(out, leave("todo", "/todo?open=new&transaction="+at))
	if shared := sharedCostID(d); shared != "" {
		out = append(out, leave("viewShared", "/household?open="+url.QueryEscape(shared)))
	} else if d.Row.Amount.IsNegative() {
		out = append(out, entry("splitHousehold", func() { p.rc.Navigate(splitHouseholdHref(ctx, d)) }))
	}
	if payment(d.Row) && !hasBillLink(d) {
		out = append(out, entry("makeBill", func() { p.rc.Navigate(makeBillHref(ctx, d)) }))
	}
	if d.CanMakeTemplate {
		out = append(out, entry("template", func() {
			id := kernel.NewID()
			p.run(ctx, "web.transactions.did.template", func(ctx context.Context) (kernel.Receipt, error) { return p.area.SaveTemplate(ctx, id, d.ID) })
		}))
	}
	return append(out, leave("history", "/activity?transaction="+at),
		widgets.MenuEntry{Separator: true}, entry("delete", func() { p.removeOpen(ctx, d.Ref) }))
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
	if d.Source == transactions.SourceRecurring {
		return true
	}
	for _, b := range d.Belongs {
		if b.Kind == transactions.LinkBill {
			return true
		}
	}
	return false
}

// nextDueAfter advances a payment day by whole months (clamping to month end) until it is strictly
// after today, so turning a past charge into a bill never creates a late bill.
func nextDueAfter(day, today time.Time) time.Time {
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	if day.IsZero() {
		return today.AddDate(0, 0, 1)
	}
	day = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	next := day
	for months := 1; !next.After(today); months++ {
		first := time.Date(day.Year(), day.Month()+time.Month(months), 1, 0, 0, 0, 0, time.UTC)
		last := first.AddDate(0, 1, -1).Day()
		next = first.AddDate(0, 0, min(day.Day(), last)-1)
	}
	return next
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
		"startDay":      {nextDueAfter(d.Day, d.Today).Format(time.DateOnly)},
		"startWay":      {way},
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
	if len(d.Members) > 0 {
		values := make([]design.FactValue, len(d.Members))
		for i, name := range d.Members {
			val := design.FactValue{Text: name}
			if i < len(d.MemberIDs) && d.MemberIDs[i] != "" {
				val.Href = "/transactions?member=" + url.QueryEscape(d.MemberIDs[i]) + "&months=all"
			}
			values[i] = val
		}
		out = append(out, design.FactItem{Term: kit.Msg("web.transactions.member"), Values: values})
	}
	if len(d.Tags) > 0 {
		values := make([]design.FactValue, len(d.Tags))
		for i, tag := range d.Tags {
			values[i] = design.FactValue{Text: tag, Href: "/transactions?tag=" + url.QueryEscape(tag) + "&months=all"}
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
		add("d.statement", i18n.T(ctx, "web.transactions.d.matched", i18n.Str("day", design.Day(ctx, d.MatchedOn, d.Today))))
	}
	for _, field := range d.Fields {
		if value, ok := d.Custom[field.Key]; ok {
			out = append(out, design.FactItem{Term: kit.Lit(field.Label), Value: ownValue(ctx, value)})
		}
	}
	return out
}

// sourceSays is how a transaction got here: by hand, from which kind of file, and whether Smart+ read it.
func sourceSays(ctx context.Context, d transactions.Details) string {
	switch {
	case d.Source == transactions.SourceManual && d.ImportID != "":
		return i18n.T(ctx, "web.transactions.d.missing")
	case d.ImportID != "" && d.ReadBy != "":
		return i18n.T(ctx, "web.transactions.d.smart."+string(cmp.Or(d.ImportForm, "file")))
	case d.ImportID != "":
		return i18n.T(ctx, "web.transactions.d.form."+string(cmp.Or(d.ImportForm, "file")))
	case d.AgreedBy != "": // The assistant only proposes. Who said yes is what people want to know later.
		return i18n.T(ctx, "web.transactions.d.agreed", i18n.Str("name", d.AgreedBy))
	case d.Source != "":
		return i18n.T(ctx, "web.transactions.source."+string(d.Source))
	}
	return ""
}
