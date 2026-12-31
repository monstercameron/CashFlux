// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// entry is a transaction in the form. The tags are typed as one text, with commas between them.
type entry struct {
	transactions.Draft
	tags string
	// eventName is that of the event to create, while EventID is newEvent.
	eventName string
	// switched says that a person used the switch for money back. Whoever only chose a category for it is
	// asked for the purchase afterwards.
	switched bool
}

// newEvent stands for an event that does not exist yet.
const newEvent = "new"

func entryOf(draft transactions.Draft) entry {
	return entry{Draft: draft, tags: strings.Join(draft.Tags, ", ")}
}

// draft is what to save. eventID is the id for an event that is new.
func (e entry) draft(eventID string) transactions.Draft {
	out := e.Draft
	if e.tags != strings.Join(out.Tags, ", ") { // else nobody touched them, and one can have a comma
		out.Tags = tagsIn(e.tags)
	}
	if e.EventID == newEvent {
		out.EventID, out.NewEvent = "", &transactions.Choice{ID: eventID, Name: e.eventName}
	}
	return out
}

func tagsIn(text string) []string {
	var out []string
	for tag := range strings.SplitSeq(text, ",") {
		if tag = strings.TrimSpace(tag); tag != "" {
			out = append(out, tag)
		}
	}
	return out
}

// seed is what the address says about a new transaction. A filter that is on fills the form too, so
// that what is added does not vanish behind it.
func (p *ledger) seed() transactions.Seed {
	word := p.rc.PeekQuery
	one := func(key string) string {
		if values := several([]string{word(key)}); len(values) == 1 && values[0] != transactions.None {
			return values[0]
		}
		return ""
	}
	out := transactions.Seed{
		AccountID: one(accountKey), CategoryID: one(categoryKey), EventID: word(eventKey),
		TemplateID: word(templateKey), Payee: word(shopKey), Line: word(lineKey), AmountText: word(amountKey),
	}
	if member := one(design.MemberKey); member != "" {
		out.MemberIDs = []string{member}
	}
	out.Day, _ = time.Parse(time.DateOnly, word(dayKey))
	if out.Day.IsZero() && word(fromKey) != "" && word(fromKey) == word(toKey) {
		out.Day, _ = time.Parse(time.DateOnly, word(fromKey))
	}
	return out
}

func currencyOf(accounts []transactions.AccountChoice, id string) string {
	for _, account := range accounts {
		if account.ID == id {
			return account.Currency
		}
	}
	return ""
}

// form adds a transaction or changes one.
func (p *ledger) form(ctx context.Context, open transactions.Form, existing bool) h.Node {
	if !existing {
		open.ID = kernel.NewID()
	}
	eventID := kernel.NewID()
	savedRefund := rx.New(false)
	removed := rx.New(false)
	closeForm := func() {
		if savedRefund.Peek() {
			p.open(panel{linkVerb, open.ID})
			return
		}
		if existing && !removed.Peek() {
			p.back()
			return
		}
		p.close()
	}
	var formModel *validate.TypedForm[entry]
	o := design.EditorOpts[entry]{
		Initial: entryOf(open.Draft), Fields: p.fields(ctx, open, existing), Close: closeForm,
		Shown:     func(m *validate.TypedForm[entry], _ []widgets.FormField[entry]) { formModel = m },
		Brought:   !existing && p.rc.PeekQuery(lineKey) != "",
		SaveLabel: kit.Msg("web.transactions.add"),
		Saved: kit.Fn(func(t *rx.Track) string {
			if savedRefund.Get(t) {
				return i18n.T(ctx, "web.transactions.did.addRefund")
			}
			return i18n.T(ctx, "web.transactions.did.add")
		}),
		Save: func(ctx context.Context, e entry) (kernel.Receipt, error) {
			rec, err := p.area.Add(ctx, e.draft(eventID))
			if err == nil && e.MoneyBack && !e.switched {
				savedRefund.Set(true)
			}
			return rec, err
		},
	}
	if existing {
		p.configureExistingForm(ctx, &o, open, eventID, removed)
	} else {
		o.Links = p.newFormLinks(open, func() *validate.TypedForm[entry] { return formModel })
	}
	return design.Editor(ctx, o)
}

func (p *ledger) configureExistingForm(ctx context.Context, o *design.EditorOpts[entry], open transactions.Form, eventID string, removed *rx.Signal[bool]) {
	save := func(stamp, formStamp kernel.Stamp) func(context.Context, entry) (kernel.Receipt, error) {
		return func(ctx context.Context, e entry) (kernel.Receipt, error) {
			return p.area.Edit(ctx, transactions.Edit{Draft: e.draft(eventID), Stamp: stamp, FormStamp: formStamp})
		}
	}
	ref := transactions.Ref{ID: open.ID, Stamp: open.Stamp}
	o.SaveLabel, o.Saved, o.Save = kit.Msg("web.transactions.form.save"), kit.Msg("web.transactions.did.edit"), save(open.Stamp, open.FormStamp)
	o.Reload = func(ctx context.Context) (entry, func(context.Context, entry) (kernel.Receipt, error), error) {
		newest, err := p.area.Form(ctx, open.ID, transactions.Seed{})
		return entryOf(newest.Draft), save(newest.Stamp, newest.FormStamp), err
	}
	o.RemoveLabel, o.Removed = kit.Msg("web.transactions.do.delete"), kit.Lit(design.Plural(ctx, "web.transactions.did.delete", 1))
	if open.Paired {
		o.RemoveLabel, o.Removed = kit.Msg("web.transactions.do.deleteTransfer"), kit.Msg("web.transactions.did.deleteTransfer")
	}
	o.Remove = func(ctx context.Context) (kernel.Receipt, error) {
		rec, err := p.area.Remove(ctx, []transactions.Ref{ref})
		if err == nil {
			removed.Set(true)
		}
		return rec, err
	}
	if open.Split {
		o.Links = append(o.Links, widgets.Action{ID: "edit-split", Label: kit.Msg("web.transactions.form.editSplit"), OnClick: func() {
			p.open(panel{splitVerb, open.ID})
		}})
	}
	if open.CanTransfer {
		o.Links = append(o.Links, widgets.Action{ID: "make-transfer", Label: kit.Msg("web.transactions.do.transfer"), OnClick: func() {
			p.open(panel{transferVerb, open.ID})
		}})
	}
}

func (p *ledger) newFormLinks(open transactions.Form, model func() *validate.TypedForm[entry]) []widgets.Action {
	var links []widgets.Action
	if len(open.Accounts) > 1 {
		links = append(links, widgets.Action{ID: "moved", Label: kit.Msg("web.transactions.form.moved"), OnClick: func() {
			m := model()
			cur := entryOf(open.Draft)
			if m != nil {
				cur = m.Value(rx.Untracked())
			}
			target := movedTransferURL(cur)
			if m != nil && !cur.hasUncarriedText(open.Draft) {
				m.Reset()
			}
			p.rc.Navigate(target, router.WithReplace())
		}})
	}
	switch { // a payment needs a category
	case len(open.Spending) == 0 && len(open.Income) == 0:
		links = append(links, startSet())
	case len(open.Spending) == 0 || len(open.Income) == 0:
		links = append(links, widgets.Action{ID: "category", Label: kit.Msg("web.transactions.form.newCategory"), Href: "/categories?open=new"})
	}
	links = append(links, widgets.Action{ID: "line", Label: kit.Msg("web.transactions.line"), OnClick: func() { p.open(panel{openVerb, lineID}) }})
	if open.HasTemplates {
		links = append(links, widgets.Action{ID: "template", Label: kit.Msg("web.transactions.form.template"), OnClick: func() { p.open(panel{openVerb, templatesID}) }})
	}
	return links
}

func (e entry) hasUncarriedText(initial transactions.Draft) bool {
	return (e.Payee != "" && e.Payee != initial.Payee) || (e.Note != "" && e.Note != initial.Note)
}

func movedTransferURL(e entry) string {
	query := url.Values{"open": {"transfer"}}
	if e.Amount != nil && e.Amount.IsPositive() {
		query.Set("amount", money.FormatMinor(e.Amount.Amount, currency.Decimals(e.Amount.Currency)))
	}
	if e.AccountID != "" {
		if e.ComesIn {
			query.Set("to", e.AccountID)
		} else {
			query.Set("account", e.AccountID)
		}
	}
	if !e.Day.IsZero() {
		query.Set("day", e.Day.Format(time.DateOnly))
	}
	return "/accounts?" + query.Encode()
}

func (p *ledger) fields(ctx context.Context, open transactions.Form, existing bool) func(*validate.TypedForm[entry]) []widgets.FormField[entry] {
	return func(m *validate.TypedForm[entry]) []widgets.FormField[entry] {
		here := func(e entry) string { return currencyOf(open.Accounts, e.AccountID) }
		amount := widgets.Field{Name: "amount", Label: kit.Msg("web.transactions.form.amount"), Required: true}
		switch {
		case !open.MatchedOn.IsZero() && existing && open.Split:
			language := design.Tongue(ctx)
			amount.Help = kit.Fn(func(t *rx.Track) string {
				language(t)
				return i18n.T(ctx, "web.transactions.form.matched", i18n.Str("day", design.DaySaid(open.MatchedOn, design.DayFull))) + " " +
					i18n.T(ctx, "web.transactions.form.splitAmountHelp")
			})
		case !open.MatchedOn.IsZero():
			amount.Help = kit.Msg("web.transactions.form.matched", i18n.Str("day", design.DaySaid(open.MatchedOn, design.DayFull)))
		case existing && open.Split:
			amount.Help = kit.Msg("web.transactions.form.splitAmountHelp")
		}
		out := []widgets.FormField[entry]{
			design.AccountAmountInput(m, amount, func(e entry) *money.Money { return e.Amount }, func(e *entry, v *money.Money) { e.Amount = v }, here),
		}
		day := design.DayInput(m, widgets.Field{Name: "day", Label: kit.Msg("web.transactions.form.day"), Required: true},
			func(e entry) time.Time { return e.Day }, func(e *entry, v time.Time) { e.Day = v })
		note := design.TextInput(m, widgets.Field{Name: "note", Kind: widgets.FieldTextarea, Label: kit.Msg("web.transactions.form.note")},
			func(e entry) string { return e.Note }, func(e *entry, v string) { e.Note = v })
		cleared := design.SwitchInput(m, widgets.Field{Name: "cleared", Label: kit.Msg("web.transactions.form.cleared"), Help: kit.Msg("web.transactions.form.cleared.help")},
			func(e entry) bool { return e.Cleared }, func(e *entry, v bool) { e.Cleared = v })
		if open.Transfer {
			if open.TwoCurrency {
				out = append(out, design.AmountInput(m, widgets.Field{Name: "received", Label: kit.Msg("web.transactions.form.received"), Required: true},
					func(e entry) *money.Money { return e.Received }, func(e *entry, v *money.Money) { e.Received = v },
					func(entry) string {
						if open.Received != nil {
							return open.Received.Currency
						}
						return ""
					}))
			}
			return append(out, day, note, cleared)
		}
		out = append(append(out, p.filingFields(ctx, m, open, existing)...), day)
		return append(out, design.Fold(kit.Msg("web.transactions.form.more"), append([]widgets.FormField[entry]{note}, append(p.rareFields(m, open), cleared)...)...)...)
	}
}

// filingFields say who was paid, what for, and with which account.
func (p *ledger) filingFields(ctx context.Context, m *validate.TypedForm[entry], open transactions.Form, existing bool) []widgets.FormField[entry] {
	const in, out = "in", "out"
	// What a payee filled in follows the payee. What a person chose stays.
	filled := transactions.Payee{CategoryID: open.CategoryID, AccountID: open.AccountID, ComesIn: open.ComesIn}
	choose := func(e *entry, name string) {
		if existing {
			e.Payee = name
			return
		}
		filled = open.ApplyPayee(&e.Draft, filled, name)
	}
	accounts := widgets.Field{Name: "account", Label: kit.Msg("web.transactions.form.account")}
	if existing {
		accounts.Help = kit.Msg("web.transactions.form.currency", i18n.Str("currency", currencyOf(open.Accounts, open.AccountID)))
	}
	fields := []widgets.FormField[entry]{
		design.ChoiceInput(m, widgets.Field{Name: "way", Label: kit.Msg("web.transactions.form.way")}, func(e entry) string {
			if e.ComesIn {
				return in
			}
			return out
		}, func(e *entry, v string) { open.SetDirection(&e.Draft, v == in) },
			[]kit.Option{{Value: out, Label: kit.Msg("web.transactions.form.out")}, {Value: in, Label: kit.Msg("web.transactions.form.in")}}),
		design.SwitchInput(m, widgets.Field{
			Name:  "moneyBack",
			Label: kit.Msg("web.transactions.form.moneyBack"),
			Help:  kit.Msg("web.transactions.form.moneyBack.help"),
			Hidden: func(t *rx.Track, _ func(string) string) bool {
				return !m.Value(t).ComesIn || (open.IsRefund && !open.OtherCurrencyRefund)
			},
		}, func(e entry) bool { return e.MoneyBack }, func(e *entry, v bool) {
			e.switched = true
			open.SetMoneyBack(&e.Draft, v)
		}),
		design.PickInput(m, widgets.Field{Name: "payee", Label: whoLabel(ctx, m)}, func(e entry) string { return e.Payee }, choose,
			func(context.Context, entry) ([]kit.Option, error) {
				names := make([]kit.Option, len(open.Payees))
				for i, payee := range open.Payees {
					names[i] = kit.Option{Value: payee.Name, Label: kit.Lit(payee.Name)}
				}
				return names, nil
			}, design.Free),
	}
	if !open.Split {
		fields = append(fields, design.PickInput(m, widgets.Field{Name: "category", Label: kit.Msg("web.transactions.form.category"), Required: true, Help: categoryHelp(ctx, m, open, existing)},
			func(e entry) string { return e.CategoryID }, func(e *entry, v string) { open.SetCategory(&e.Draft, v) },
			func(ctx context.Context, e entry) ([]kit.Option, error) {
				if !e.ComesIn || (e.MoneyBack && e.switched) {
					return optionsOf(open.Spending), nil
				}
				return incomingCategoryOptions(ctx, open), nil
			}))
	}
	opts := accountOptions(open.Accounts)
	if len(opts) > 4 && open.AccountID != "" {
		accounts.Kind, accounts.Options = widgets.FieldSelect, opts
		return append(fields, design.TextInput(m, accounts,
			func(e entry) string { return e.AccountID }, func(e *entry, v string) { e.AccountID = v }))
	}
	return append(fields, design.ChoiceInput(m, accounts,
		func(e entry) string { return e.AccountID }, func(e *entry, v string) { e.AccountID = v }, opts))
}

func isSpendingCategory(open transactions.Form, id string) bool {
	return id != "" && slices.ContainsFunc(open.Spending, func(c transactions.Choice) bool { return c.ID == id })
}

// categoryHelp says how money that comes in under a category for spending counts, or notes
// that the category was filled in from the last time this payee was paid.
func categoryHelp(ctx context.Context, m *validate.TypedForm[entry], open transactions.Form, existing bool) kit.Text {
	language := design.Tongue(ctx)
	return kit.Fn(func(t *rx.Track) string {
		language(t)
		now := m.Value(t)
		if now.ComesIn && now.MoneyBack {
			return i18n.T(ctx, "web.transactions.form.moneyBackHelp")
		}
		if now.ComesIn && (!open.IsRefund || open.OtherCurrencyRefund) && isSpendingCategory(open, now.CategoryID) {
			return i18n.T(ctx, "web.transactions.form.refundHelp")
		}
		if known, ok := open.MatchPayee(now.Payee); !existing && ok && known.CategoryID != "" && known.CategoryID == now.CategoryID && known.ComesIn == now.ComesIn {
			return i18n.T(ctx, "web.transactions.form.filled", design.Named("payee", now.Payee))
		}
		return ""
	})
}

// whoLabel asks who paid when the money comes in, and where it was spent when it goes out.
func whoLabel(ctx context.Context, m *validate.TypedForm[entry]) kit.Text {
	language := design.Tongue(ctx)
	return kit.Fn(func(t *rx.Track) string {
		language(t)
		if m.Value(t).ComesIn {
			return i18n.T(ctx, "web.transactions.form.whom")
		}
		return i18n.T(ctx, "web.transactions.form.where")
	})
}

// rareFields are those few people need, for behind the fold.
func (p *ledger) rareFields(m *validate.TypedForm[entry], open transactions.Form) []widgets.FormField[entry] {
	out := []widgets.FormField[entry]{
		design.TextInput(m, widgets.Field{Name: "tags", Label: kit.Msg("web.transactions.form.tags"), Help: kit.Msg("web.transactions.form.tags.help")},
			func(e entry) string { return e.tags }, func(e *entry, v string) { e.tags = v }),
	}
	hasGroup := slices.Contains(open.Draft.MemberIDs, householdMember)
	if len(open.Members) > 1 || hasGroup {
		options := optionsOf(open.Members)
		if hasGroup {
			options = append(options, kit.Option{Value: householdMember, Label: kit.Msg("web.transactions.member.household")})
		}
		out = append(out, design.ListInput(m, widgets.Field{Name: "memberIds", Label: kit.Msg("web.transactions.form.for"), Help: kit.Msg("web.transactions.form.for.help")},
			func(e entry) []string { return e.MemberIDs }, func(e *entry, v []string) { e.MemberIDs = v }, options))
	}
	events := append([]kit.Option{{Label: kit.Msg("web.transactions.form.event.none")}}, optionsOf(open.Events)...)
	out = append(out, design.ChoiceInput(m, widgets.Field{Name: "event", Label: kit.Msg("web.transactions.form.event")},
		func(e entry) string { return e.EventID }, func(e *entry, v string) { e.EventID = v },
		append(events, kit.Option{Value: newEvent, Label: kit.Msg("web.transactions.form.event.new")})),
		design.TextInput(m, widgets.Field{Name: "newEvent", Label: kit.Msg("web.transactions.form.event.name"), Help: kit.Msg("web.transactions.form.event.name.help"), Required: true,
			Hidden: func(t *rx.Track, _ func(string) string) bool { return m.Value(t).EventID != newEvent }},
			func(e entry) string { return e.eventName }, func(e *entry, v string) { e.eventName = v }),
		design.SwitchInput(m, widgets.Field{Name: "leftOut", Label: kit.Msg("web.transactions.do.leave")},
			func(e entry) bool { return e.LeftOut }, func(e *entry, v bool) { e.LeftOut = v }))
	own := make([]design.CustomField, len(open.Fields))
	for i, field := range open.Fields {
		own[i] = design.CustomField{Key: field.Key, Label: field.Label, Kind: string(field.Type), Options: field.Options, Required: field.Required}
	}
	return append(out, design.CustomInputs(m, own, func(e entry) map[string]any { return e.Custom }, func(e *entry, v map[string]any) { e.Custom = v })...)
}

func optionsOf(choices []transactions.Choice) []kit.Option {
	out := make([]kit.Option, len(choices))
	for i, choice := range choices {
		out[i] = kit.Option{Value: choice.ID, Label: kit.Lit(choice.Name)}
	}
	return out
}

func incomingCategoryOptions(ctx context.Context, open transactions.Form) []kit.Option {
	incomeGroup := kit.Msg("web.transactions.form.group.income")
	refundGroup := kit.Msg("web.transactions.form.group.refund")
	out := make([]kit.Option, 0, len(open.Income)+len(open.Spending))
	for _, choice := range open.Income {
		out = append(out, kit.Option{Value: choice.ID, Label: kit.Lit(choice.Name), Group: incomeGroup})
	}
	for _, choice := range open.Spending {
		label := i18n.T(ctx, "web.transactions.form.refundOption", design.Named("name", choice.Name))
		out = append(out, kit.Option{Value: choice.ID, Label: kit.Lit(label), Group: refundGroup})
	}
	return out
}

func accountOptions(accounts []transactions.AccountChoice) []kit.Option {
	out := make([]kit.Option, len(accounts))
	for i, account := range accounts {
		out[i] = kit.Option{Value: account.ID, Label: kit.Lit(account.Name)}
	}
	return out
}
