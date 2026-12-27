// SPDX-License-Identifier: MIT

package investments

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// draft is a holding as filled in on the form. The price and the day of purchase are only asked for a
// new one: later the price has its own drawer and every purchase its own form.
type draft struct {
	ID               string
	Account          string
	Ticker, Name     string
	Class            string
	Shares           *int64
	Paid             *money.Money
	Price            *int64
	Priced, Bought   time.Time
	Option           bool
	Expires          time.Time
	Fee              *int64
	Industry, Region string
}

func draftOf(e investments.Edit, account string) draft {
	out := draft{
		ID: e.HoldingID, Account: cmp.Or(e.AccountID, account), Ticker: e.Ticker, Name: e.Name, Class: string(e.Class),
		Shares: new(int64(e.Shares)), Paid: e.Paid, Industry: e.Industry, Region: e.Region,
		Option: e.Option, Expires: e.Expires,
	}
	if e.Fee != nil {
		out.Fee = new(int64(*e.Fee))
	}
	return out
}

func (d draft) details() investments.Details {
	out := investments.Details{Ticker: d.Ticker, Name: d.Name, Class: investments.Class(d.Class), Industry: d.Industry, Region: d.Region, Option: d.Option, Expires: d.Expires}
	if d.Fee != nil {
		out.Fee = new(investments.Decimal(*d.Fee))
	}
	return out
}

// currencyIn is the currency of an account that the form offers, or of the holding being edited.
func currencyIn(form investments.Form, accountID string) string {
	if form.Edit != nil {
		if form.Edit.Currency != "" {
			return form.Edit.Currency
		}
		if form.Edit.Paid != nil {
			return form.Edit.Paid.Currency
		}
	}
	if form.Account != nil {
		return form.Account.Currency
	}
	for _, account := range form.Accounts {
		if account.ID == accountID {
			return account.Currency
		}
	}
	return ""
}

// add makes a new holding. accountID is that of the account it was opened from, if any.
func (p *page) add(ctx context.Context, form investments.Form, accountID string) h.Node {
	start := draft{ID: kernel.NewID(), Account: accountID, Priced: form.Today}
	if currencyIn(form, accountID) == "" {
		start.Account = ""
		if len(form.Accounts) > 0 {
			start.Account = form.Accounts[0].ID
		}
	}
	return design.Editor(ctx, design.EditorOpts[draft]{
		Initial: start, Close: p.close, Fields: func(m *validate.TypedForm[draft]) []widgets.FormField[draft] { return draftFields(ctx, m, form) },
		SaveLabel: kit.Msg("web.investments.form.save"), Saved: kit.Msg("web.investments.form.saved"),
		Save: func(ctx context.Context, d draft) (kernel.Receipt, error) {
			out := investments.Draft{ID: d.ID, AccountID: d.Account, Details: d.details(), Shares: typed(d.Shares), Paid: d.Paid, Priced: d.Priced, Bought: d.Bought}
			if d.Price != nil {
				out.Price = &investments.Price{Units: typed(d.Price), Currency: currencyIn(form, d.Account)}
			}
			return p.area.Add(ctx, out)
		},
	})
}

// edit changes what a holding is, where it belongs, how many shares there are and what they cost.
func (p *page) edit(ctx context.Context, form investments.Form) h.Node {
	save := func(stamp kernel.Stamp) func(context.Context, draft) (kernel.Receipt, error) {
		return func(ctx context.Context, d draft) (kernel.Receipt, error) {
			return p.area.Edit(ctx, investments.Edit{HoldingID: d.ID, AccountID: d.Account, Details: d.details(), Shares: typed(d.Shares), Paid: d.Paid, Stamp: stamp})
		}
	}
	return design.Editor(ctx, design.EditorOpts[draft]{
		Initial: draftOf(*form.Edit, form.Account.ID), Close: p.close, Save: save(form.Edit.Stamp),
		Fields:    func(m *validate.TypedForm[draft]) []widgets.FormField[draft] { return draftFields(ctx, m, form) },
		SaveLabel: kit.Msg("web.investments.form.save"), Saved: kit.Msg("web.investments.form.edited"),
		Says: func(ctx context.Context, d draft) ([]design.Sentence, error) {
			if d.Account == "" || d.Account == form.Account.ID {
				return nil, nil
			}
			move, err := p.area.PreviewMove(ctx, d.ID, d.Account)
			if err != nil {
				var invalid *kernel.InvalidError
				if errors.As(err, &invalid) && slices.ContainsFunc(invalid.Problems, func(p kernel.Problem) bool { return p.Code == investments.ProblemOtherAccount }) {
					return []design.Sentence{design.Written(design.Word("problem", design.Use(ctx).Problem(err)))}, nil
				}
				return nil, err
			}
			return wouldMove(ctx, move), nil
		},
		Reload: func(ctx context.Context) (draft, func(context.Context, draft) (kernel.Receipt, error), error) {
			now, err := p.area.Form(ctx, form.Edit.HoldingID)
			if err != nil {
				return draft{}, nil, err
			}
			return draftOf(*now.Edit, now.Account.ID), save(now.Edit.Stamp), nil
		},
	})
}

func accountOptions(form investments.Form) []kit.Option {
	sameCurrency := ""
	if form.Account != nil {
		sameCurrency = form.Account.Currency
	}
	out := make([]kit.Option, len(form.Accounts))
	for i, account := range form.Accounts {
		label := account.Name
		if sameCurrency != "" && account.Currency != "" && account.Currency != sameCurrency {
			label += " (" + account.Currency + ")"
		}
		out[i] = kit.Option{Value: account.ID, Label: kit.Lit(label)}
	}
	return out
}

func wouldMove(ctx context.Context, move investments.Move) []design.Sentence {
	out := []design.Sentence{design.Say("web.investments.move.stays", design.Word("account", move.From.Account))}
	if move.Sales > 0 {
		out = append(out, design.SayCount("web.investments.move.sales", move.Sales))
	}
	for _, side := range []investments.MoveSide{move.From, move.To} {
		out = append(out, design.Say("web.investments.move.side",
			design.Word("account", side.Account),
			design.Word("before", heldWorth(ctx, side.Before)),
			design.Word("after", heldWorth(ctx, side.After)),
			design.Word("balance", exact(side.Balance)),
		))
		if side.Behind {
			out = append(out, design.Say("web.investments.move.behind",
				design.Word("account", side.Account),
				design.Word("balance", exact(side.Balance)),
				design.Word("value", exact(side.After.Amount)),
			))
		}
	}
	return out
}

func heldWorth(ctx context.Context, w investments.HeldWorth) string {
	var missing []string
	if len(w.Missing) > 0 {
		missing = append(missing, i18n.T(ctx, "web.investments.move.noRate", i18n.Str("currencies", joinCurrencies(ctx, w.Missing))))
	}
	if w.NoValue > 0 {
		missing = append(missing, plural(ctx, "web.investments.move.noValue", w.NoValue))
	}
	if len(missing) == 0 {
		return exact(w.Amount)
	}
	note := strings.Join(missing, i18n.T(ctx, "web.investments.sep"))
	if w.Amount.IsZero() {
		return note
	}
	return exact(w.Amount) + " (" + note + ")"
}

// alwaysChoiceInput is design.ChoiceInput for a required field that always starts with a value:
// when rendered as a select (>4 options) it omits the redundant "Choose one" placeholder.
func alwaysChoiceInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) string, set func(*T, string), options []kit.Option) widgets.FormField[T] {
	if len(options) <= 4 {
		return design.ChoiceInput(model, field, get, set, options)
	}
	field.Kind, field.Options = widgets.FieldSelect, options
	return design.TextInput(model, field, get, set)
}

func draftFields(ctx context.Context, m *validate.TypedForm[draft], form investments.Form) []widgets.FormField[draft] {
	isNew := form.Edit == nil
	money2 := func(d draft) string { return currencyIn(form, d.Account) }
	field := func(name string) widgets.Field {
		return widgets.Field{Name: name, Label: kit.Msg("web.investments.form." + name)}
	}
	with := func(f widgets.Field, help string) widgets.Field {
		f.Help = kit.Msg("web.investments.form." + help)
		return f
	}
	// An option is counted in contracts, and entering it by the share makes it a hundred times too small.
	forOptions := func(f widgets.Field, help string) widgets.Field {
		f.Help = kit.Fn(func(t *rx.Track) string {
			if !m.Value(t).Option {
				return ""
			}
			return i18n.T(ctx, "web.investments.form."+help)
		})
		return f
	}
	required := func(f widgets.Field) widgets.Field { f.Required = true; return f }

	var fields []widgets.FormField[draft]
	if isNew || len(form.Accounts) > 1 {
		fields = append(fields, alwaysChoiceInput(m, required(field("account")), func(d draft) string { return d.Account }, func(d *draft, v string) { d.Account = v }, accountOptions(form)))
	}
	fields = append(fields,
		design.TextInput(m, with(field("ticker"), "ticker.help"), func(d draft) string { return d.Ticker }, func(d *draft, v string) { d.Ticker = v }),
		design.TextInput(m, field("name"), func(d draft) string { return d.Name }, func(d *draft, v string) { d.Name = v }),
		design.SwitchInput(m, field("option"), func(d draft) bool { return d.Option }, func(d *draft, v bool) { d.Option = v }),
		design.DayInput(m, hiddenWhile(field("expires"), m, func(d draft) bool { return !d.Option }), func(d draft) time.Time { return d.Expires }, func(d *draft, v time.Time) { d.Expires = v }),
		design.DecimalInput(m, forOptions(required(field("shares")), "shares.option"), func(d draft) *int64 { return d.Shares }, func(d *draft, v *int64) { d.Shares = v }, investments.DecimalPlaces),
		design.AmountInput(m, with(field("paid"), "unknown"), func(d draft) *money.Money { return d.Paid }, func(d *draft, v *money.Money) { d.Paid = v }, money2),
	)
	if isNew {
		fields = append(fields,
			design.DecimalInput(m, forOptions(field("price"), "price.option"), func(d draft) *int64 { return d.Price }, func(d *draft, v *int64) { d.Price = v }, investments.DecimalPlaces),
			design.DayInput(m, hiddenWhile(field("priced"), m, func(d draft) bool { return d.Price == nil }), func(d draft) time.Time { return d.Priced }, func(d *draft, v time.Time) { d.Priced = v }))
	}
	more := []widgets.FormField[draft]{
		design.ChoiceInput(m, field("class"), func(d draft) string { return d.Class }, func(d *draft, v string) { d.Class = v }, classOptions()),
		design.DecimalInput(m, with(field("fee"), "fee.help"), func(d draft) *int64 { return d.Fee }, func(d *draft, v *int64) { d.Fee = v }, investments.DecimalPlaces),
		design.PickInput(m, field("industry"), func(d draft) string { return d.Industry }, func(d *draft, v string) { d.Industry = v }, wordOptions(form.Industries), design.Free),
		design.PickInput(m, field("region"), func(d draft) string { return d.Region }, func(d *draft, v string) { d.Region = v }, wordOptions(form.Regions), design.Free),
	}
	if isNew {
		more = append(more, design.DayInput(m, with(field("bought"), "bought.help"), func(d draft) time.Time { return d.Bought }, func(d *draft, v time.Time) { d.Bought = v }))
	}
	return append(fields, design.Fold(kit.Msg("web.investments.form.more"), more...)...)
}

func hiddenWhile[T any](field widgets.Field, m *validate.TypedForm[T], hidden func(T) bool) widgets.Field {
	field.Hidden = func(t *rx.Track, _ func(string) string) bool { return hidden(m.Value(t)) }
	return field
}

// classOptions start with the one for holdings nobody has sorted.
func classOptions() []kit.Option {
	out := []kit.Option{{Value: string(investments.Unsorted), Label: kit.Msg("web.investments.mix.none")}}
	for _, class := range investments.Classes() {
		if class != investments.Unsorted {
			out = append(out, kit.Option{Value: string(class), Label: kit.Msg(classKey(class))})
		}
	}
	return out
}

func wordOptions(words []string) func(context.Context, draft) ([]kit.Option, error) {
	return func(context.Context, draft) ([]kit.Option, error) {
		out := make([]kit.Option, len(words))
		for i, word := range words {
			out[i] = kit.Option{Value: word, Label: kit.Lit(word)}
		}
		return out, nil
	}
}

// indexing is an index as filled in on the form.
type indexing struct{ Name, Table string }

// index asks for the index to compare with, and says how much of it could be read before it is saved.
func (p *page) index(ctx context.Context) h.Node {
	name := p.data.Peek().IndexName
	o := design.EditorOpts[indexing]{
		Initial: indexing{Name: name}, Close: p.close,
		SaveLabel: kit.Msg("web.investments.index.save"), Saved: kit.Msg("web.investments.index.saved"),
		Save: func(ctx context.Context, i indexing) (kernel.Receipt, error) {
			return p.area.SetIndex(ctx, investments.Index(i))
		},
		Says: func(ctx context.Context, i indexing) ([]design.Sentence, error) {
			if i.Table == "" {
				return nil, nil
			}
			read, err := p.area.ReadIndex(ctx, investments.Index(i))
			if err != nil {
				return nil, err
			}
			return understood(ctx, read, p.data.Peek().Today), nil
		},
		Fields: func(m *validate.TypedForm[indexing]) []widgets.FormField[indexing] {
			return []widgets.FormField[indexing]{
				design.TextInput(m, widgets.Field{Name: "name", Label: kit.Msg("web.investments.index.name"), Required: true},
					func(i indexing) string { return i.Name }, func(i *indexing, v string) { i.Name = v }),
				design.TextInput(m, widgets.Field{Name: "table", Kind: widgets.FieldTextarea, Label: kit.Msg("web.investments.index.values"), Help: kit.Msg("web.investments.index.help"), Required: true},
					func(i indexing) string { return i.Table }, func(i *indexing, v string) { i.Table = v }),
			}
		},
	}
	if name != "" {
		o.Remove = p.area.RemoveIndex
		o.RemoveLabel, o.Removed = kit.Msg("web.investments.index.remove"), kit.Msg("web.investments.index.removed")
	}
	return design.Editor(ctx, o)
}

func understood(ctx context.Context, read investments.IndexPreview, today time.Time) []design.Sentence {
	var out []design.Sentence
	if read.Days > 0 {
		out = append(out, design.SayCount("web.investments.index.read", read.Days,
			design.Word("from", design.Day(ctx, read.From, today)), design.Word("to", design.Day(ctx, read.To, today))))
	}
	if read.Unread > 0 {
		out = append(out, design.SayCount("web.investments.index.skipped", read.Unread))
	}
	return out
}

// nameOf is what people call a holding: its name, or its ticker when it has none.
func nameOf(name, ticker string) i18n.Arg { return i18n.Str("name", cmp.Or(name, ticker)) }
