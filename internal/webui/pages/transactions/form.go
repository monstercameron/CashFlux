// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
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
}

// newEvent stands for an event that does not exist yet.
const newEvent = "new"

func entryOf(draft transactions.Draft) entry {
	return entry{Draft: draft, tags: strings.Join(draft.Tags, ", ")}
}

// draft is what to save. eventID is the id for an event that is new.
func (e entry) draft(eventID string) transactions.Draft {
	out := e.Draft
	out.Tags = tagsIn(e.tags)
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
		TemplateID: word(templateKey), Payee: word(shopKey), Line: word(lineKey),
	}
	if member := one(design.MemberKey); member != "" {
		out.MemberIDs = []string{member}
	}
	out.Day, _ = time.Parse(time.DateOnly, word(dayKey))
	return out
}

// seedAmount reads the amount of the address in the currency of the account the form begins with.
func (p *ledger) seedAmount(form *transactions.Form) {
	code := currencyOf(form.Accounts, form.AccountID)
	if amount, err := money.ParseMinor(p.rc.PeekQuery(amountKey), currency.Decimals(code)); err == nil && amount > 0 {
		value := money.New(amount, code)
		form.Amount = &value
	}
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
	o := design.EditorOpts[entry]{
		Initial: entryOf(open.Draft), Fields: p.fields(ctx, open, existing), Close: p.close,
		SaveLabel: kit.Msg("web.transactions.add"), Saved: kit.Msg("web.transactions.did.add"),
		Save: func(ctx context.Context, e entry) (kernel.Receipt, error) { return p.area.Add(ctx, e.draft(eventID)) },
	}
	if existing {
		save := func(stamp kernel.Stamp) func(context.Context, entry) (kernel.Receipt, error) {
			return func(ctx context.Context, e entry) (kernel.Receipt, error) {
				return p.area.Edit(ctx, transactions.Edit{Draft: e.draft(eventID), Stamp: stamp})
			}
		}
		ref := transactions.Ref{ID: open.ID, Stamp: open.Stamp}
		o.SaveLabel, o.Saved, o.Save = kit.Msg("web.transactions.form.save"), kit.Msg("web.transactions.did.edit"), save(open.Stamp)
		o.Reload = func(ctx context.Context) (entry, func(context.Context, entry) (kernel.Receipt, error), error) {
			newest, err := p.area.Form(ctx, open.ID, transactions.Seed{})
			return entryOf(newest.Draft), save(newest.Stamp), err
		}
		o.RemoveLabel, o.Removed = kit.Msg("web.transactions.do.delete"), kit.Lit(plural(ctx, "web.transactions.did.delete", 1))
		o.Remove = func(ctx context.Context) (kernel.Receipt, error) { return p.area.Remove(ctx, []transactions.Ref{ref}) }
	} else {
		if len(open.Accounts) > 1 {
			o.Links = append(o.Links, widgets.Action{ID: "moved", Label: kit.Msg("web.transactions.form.moved"), Href: "/accounts?open=transfer"})
		}
		switch { // a payment needs a category
		case len(open.Spending) == 0 && len(open.Income) == 0:
			o.Links = append(o.Links, startSet())
		case len(open.Spending) == 0 || len(open.Income) == 0:
			o.Links = append(o.Links, widgets.Action{ID: "category", Label: kit.Msg("web.transactions.form.newCategory"), Href: "/categories?open=new"})
		}
		o.Links = append(o.Links, widgets.Action{ID: "line", Label: kit.Msg("web.transactions.line"), OnClick: func() { p.open(panel{openVerb, lineID}) }})
		if open.HasTemplates {
			o.Links = append(o.Links, widgets.Action{ID: "template", Label: kit.Msg("web.transactions.form.template"), OnClick: func() { p.open(panel{openVerb, templatesID}) }})
		}
	}
	return design.Editor(ctx, o)
}

func (p *ledger) fields(ctx context.Context, open transactions.Form, existing bool) func(*validate.TypedForm[entry]) []widgets.FormField[entry] {
	return func(m *validate.TypedForm[entry]) []widgets.FormField[entry] {
		here := func(e entry) string { return currencyOf(open.Accounts, e.AccountID) }
		amount := widgets.Field{Name: "amount", Label: kit.Msg("web.transactions.form.amount"), Required: true}
		if !open.MatchedOn.IsZero() {
			amount.Help = kit.Msg("web.transactions.form.matched", i18n.Str("day", design.Day(ctx, open.MatchedOn, p.today(rx.Untracked()))))
		}
		out := []widgets.FormField[entry]{
			design.AmountInput(m, amount, func(e entry) *money.Money { return e.Amount }, func(e *entry, v *money.Money) { e.Amount = v }, here),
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
	categories := func(e entry) []transactions.Choice {
		if e.ComesIn {
			return open.Income
		}
		return open.Spending
	}
	direct := func(e *entry, comesIn bool) {
		e.ComesIn = comesIn
		if !slices.ContainsFunc(categories(*e), func(c transactions.Choice) bool { return c.ID == e.CategoryID }) {
			e.CategoryID = ""
		}
	}
	last := func(name string) transactions.Payee {
		for _, payee := range open.Payees {
			if payee.Name == name {
				return payee
			}
		}
		return transactions.Payee{}
	}
	// What a payee filled in follows the payee. What a person chose stays.
	filled := transactions.Payee{CategoryID: open.CategoryID, AccountID: open.AccountID, ComesIn: open.ComesIn}
	choose := func(e *entry, name string) {
		e.Payee = name
		known := last(name)
		if existing || known.Name == "" {
			return
		}
		if e.ComesIn == filled.ComesIn {
			direct(e, known.ComesIn)
		}
		if e.CategoryID == filled.CategoryID || e.CategoryID == "" {
			e.CategoryID = known.CategoryID
		}
		if e.AccountID == filled.AccountID && known.AccountID != "" {
			e.AccountID = known.AccountID
		}
		filled = transactions.Payee{CategoryID: e.CategoryID, AccountID: e.AccountID, ComesIn: e.ComesIn}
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
		}, func(e *entry, v string) { direct(e, v == in) },
			[]kit.Option{{Value: out, Label: kit.Msg("web.transactions.form.out")}, {Value: in, Label: kit.Msg("web.transactions.form.in")}}),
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
		fields = append(fields, design.PickInput(m, widgets.Field{Name: "category", Label: kit.Msg("web.transactions.form.category"), Help: asLastTime(ctx, m, last, existing)},
			func(e entry) string { return e.CategoryID }, func(e *entry, v string) { e.CategoryID = v },
			func(_ context.Context, e entry) ([]kit.Option, error) { return optionsOf(categories(e)), nil }))
	}
	return append(fields, design.ChoiceInput(m, accounts,
		func(e entry) string { return e.AccountID }, func(e *entry, v string) { e.AccountID = v }, accountOptions(open.Accounts)))
}

// asLastTime says that the category was filled in from the last time this payee was paid.
func asLastTime(ctx context.Context, m *validate.TypedForm[entry], last func(string) transactions.Payee, existing bool) kit.Text {
	return kit.Fn(func(t *rx.Track) string {
		now := m.Value(t)
		if known := last(now.Payee); !existing && known.CategoryID != "" && known.CategoryID == now.CategoryID {
			return i18n.T(ctx, "web.transactions.form.filled", i18n.Str("payee", now.Payee))
		}
		return ""
	})
}

// whoLabel asks who paid when the money comes in, and where it was spent when it goes out.
func whoLabel(ctx context.Context, m *validate.TypedForm[entry]) kit.Text {
	return kit.Fn(func(t *rx.Track) string {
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
	if len(open.Members) > 1 {
		out = append(out, design.ListInput(m, widgets.Field{Name: "memberIds", Label: kit.Msg("web.transactions.form.for"), Help: kit.Msg("web.transactions.form.for.help")},
			func(e entry) []string { return e.MemberIDs }, func(e *entry, v []string) { e.MemberIDs = v }, optionsOf(open.Members)))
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

func accountOptions(accounts []transactions.AccountChoice) []kit.Option {
	out := make([]kit.Option, len(accounts))
	for i, account := range accounts {
		out[i] = kit.Option{Value: account.ID, Label: kit.Lit(account.Name)}
	}
	return out
}
