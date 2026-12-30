// SPDX-License-Identifier: MIT

package recurring

import (
	"cmp"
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
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Which way the money goes, as the form asks it.
const (
	goesOut = "out"
	comesIn = "in"
)

// Who sees to it that an item is paid.
const (
	bySelf = "self"
	byThem = "them"
	byApp  = "app"
)

func howOf(postsItself, paidByBiller bool) string {
	switch {
	case postsItself:
		return byApp
	case paidByBiller:
		return byThem
	}
	return bySelf
}

// draft is an item in its form. A person types an amount above zero and says which way it goes; the
// kernel tells the two apart by the sign.
type draft struct {
	recurring.Draft
	Way  string
	Size *money.Money
	// Code is the currency of the amount: that of the account, once one is chosen.
	Code string
	How  string
	// DaysChosen says that the two days of a month are what somebody wants, and not only follow the next date.
	DaysChosen bool
}

func drafted(in recurring.Draft) draft {
	out := draft{Draft: in, Way: goesOut, Code: in.Amount.Currency, How: howOf(in.PostsItself, in.PaidByBiller), DaysChosen: in.MonthDays != recurring.MonthDays{}}
	if in.Amount.IsPositive() {
		out.Way = comesIn
	}
	if plain, err := in.Amount.AbsChecked(); err == nil && !plain.IsZero() {
		out.Size = &plain
	}
	return out
}

func (d draft) filledIn() (recurring.Draft, error) {
	if d.Size != nil && !d.Size.IsPositive() {
		return recurring.Draft{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "amount", Code: recurring.ProblemAmount}}}
	}
	out := d.Draft
	out.Amount = money.Zero(d.Code)
	if d.Size != nil {
		out.Amount = *d.Size
	}
	if d.Way == goesOut {
		neg, err := out.Amount.NegChecked()
		if err != nil {
			return recurring.Draft{}, err
		}
		out.Amount = neg
	}
	out.PostsItself, out.PaidByBiller = d.How == byApp, d.How == byThem && d.Way == goesOut
	return out, nil
}

// form adds or changes an item.
func (p *page) form(ctx context.Context, open record) h.Node {
	o := design.EditorOpts[draft]{Fields: inputs(ctx, open.choices, p.data.Peek().Today), Close: p.back}
	if open.panel.adds() {
		o.Initial = p.start(open.choices)
		o.SaveLabel, o.Saved = kit.Msg("web.recurring.form.new"), kit.Msg("web.recurring.form.added")
		o.Save = func(ctx context.Context, d draft) (kernel.Receipt, error) {
			filled, err := d.filledIn()
			if err != nil {
				return kernel.Receipt{}, err
			}
			return p.area.Add(ctx, filled)
		}
		return design.Editor(ctx, o)
	}
	id := open.panel.id
	save := func(form recurring.Form) func(context.Context, draft) (kernel.Receipt, error) {
		return func(ctx context.Context, d draft) (kernel.Receipt, error) {
			filled, err := d.filledIn()
			if err != nil {
				return kernel.Receipt{}, err
			}
			form.Draft = filled
			return p.area.Edit(ctx, form)
		}
	}
	o.Initial, o.Save = drafted(open.form.Draft), save(open.form)
	o.Reload = func(ctx context.Context) (draft, func(context.Context, draft) (kernel.Receipt, error), error) {
		newest, err := p.area.Form(ctx, id)
		return drafted(newest.Draft), save(newest), err
	}
	o.RemoveLabel = kit.Msg("web.recurring.do.remove")
	o.Removed = kit.Lit(i18n.T(ctx, "web.recurring.did.removed", design.Named("name", open.form.Name)))
	deleted := false
	o.Remove = func(ctx context.Context) (kernel.Receipt, error) {
		r, err := p.area.Remove(ctx, id)
		if err == nil {
			deleted = true
		}
		return r, err
	}
	o.Close = func() {
		if deleted {
			p.close()
			return
		}
		p.back()
	}
	return design.Editor(ctx, o)
}

// start is a new bill, with what the address fills in.
func (p *page) start(known recurring.Choices) draft {
	s := p.data.Peek()
	out := draft{Way: goesOut, How: bySelf, Code: s.Base, Draft: recurring.Draft{ID: kernel.NewID(), Cadence: monthly, NextDue: s.Today,
		PaidWith: p.rc.PeekQuery(startPaidWithKey)}}
	pick := func(startKey, legacyKey string) string {
		return cmp.Or(p.rc.PeekQuery(startKey), p.rc.PeekQuery(legacyKey))
	}
	if pick(startWayKey, wayKey) == comesIn || p.look(rx.Untracked()).kind == recurring.Income {
		out.Way = comesIn
	}
	if id := pick(startAccountKey, accountKey); currencyOf(known.Accounts, id) != "" {
		out.paidFrom(known.Accounts, id)
	}
	if id := pick(startCategoryKey, categoryKey); categoryMatchesWay(known.Categories, id, out.Way) {
		out.CategoryID = id
	}
	if title := pick(startTitleKey, titleKey); title != "" {
		out.Name = title
	}
	wantCurrency := strings.ToUpper(strings.TrimSpace(p.rc.PeekQuery(startCurrencyKey)))
	if wantCurrency != "" && wantCurrency != out.Code {
		if match := firstAccountInCurrency(known.Accounts, wantCurrency); match != "" {
			out.paidFrom(known.Accounts, match)
		}
	}
	if wantCurrency == "" || wantCurrency == out.Code {
		if minor, err := money.ParseMinor(pick(startAmountKey, amountKey), currency.Decimals(out.Code)); err == nil && minor > 0 {
			amount := money.New(minor, out.Code)
			out.Size = &amount
		}
	}
	if day, err := time.Parse(time.DateOnly, pick(startDayKey, dayKey)); err == nil {
		out.NextDue = day
	}
	return out
}

func firstAccountInCurrency(accounts []recurring.Choice, code string) string {
	for _, a := range accounts {
		if strings.EqualFold(a.Currency, code) {
			return a.ID
		}
	}
	return ""
}

// paidFrom chooses the account, whose currency the amount then has.
func (d *draft) paidFrom(accounts []recurring.Choice, id string) {
	d.AccountID = id
	if code := currencyOf(accounts, id); code != "" {
		d.Code = code
	}
}

// How often an item can come back, in the words of the kernel.
const (
	twiceAMonth = "semimonthly"
	monthly     = "monthly"
	quarterly   = "quarterly"
	twiceAYear  = "twice-a-year"
	yearly      = "yearly"
)

// cadences are the ones the form offers. An item that comes every day keeps that.
var cadences = []string{"weekly", "biweekly", "every-4-weeks", twiceAMonth, monthly, quarterly, twiceAYear, yearly}

// setText writes a word into a field with a type of its own.
func setText[T ~string](to *T, word string) { *to = T(word) }

// selectInput renders an always-selected dropdown without an empty placeholder option.
func selectInput(m *validate.TypedForm[draft], field widgets.Field, get func(draft) string, set func(*draft, string), opts []kit.Option) widgets.FormField[draft] {
	field.Kind, field.Options = widgets.FieldSelect, opts
	return design.TextInput(m, field, get, set)
}

func inputs(ctx context.Context, known recurring.Choices, today time.Time) func(*validate.TypedForm[draft]) []widgets.FormField[draft] {
	return func(m *validate.TypedForm[draft]) []widgets.FormField[draft] {
		rhythms := cadences
		if now := string(m.Peek().Cadence); !slices.Contains(rhythms, now) {
			rhythms = append(slices.Clone(rhythms), now)
		}
		tongue := design.Tongue(ctx)
		account := kit.Fn(func(t *rx.Track) string {
			tongue(t)
			if m.Value(t).Way == comesIn {
				return i18n.T(ctx, "web.recurring.item.into")
			}
			return i18n.T(ctx, "web.recurring.item.account")
		})
		before := m.Peek().Size
		changed := kit.Fn(func(t *rx.Track) string {
			tongue(t)
			if now := m.Value(t).Size; before == nil || now == nil || *now == *before {
				return ""
			}
			return i18n.T(ctx, "web.recurring.form.amount.help")
		})
		out := []widgets.FormField[draft]{
			design.ChoiceInput(m, widgets.Field{Name: "way", Label: kit.Msg("web.recurring.form.way")},
				func(d draft) string { return d.Way }, func(d *draft, v string) {
					d.Way = v
					if d.CategoryID != "" && !categoryMatchesWay(known.Categories, d.CategoryID, v) {
						d.CategoryID = ""
					}
				}, design.WordOptions("web.recurring.form.", goesOut, comesIn)),
			design.TextInput(m, widgets.Field{Name: "name", Label: kit.Msg("web.recurring.form.name"), Required: true},
				func(d draft) string { return d.Name }, func(d *draft, v string) { d.Name = v }),
			design.AccountAmountInput(m, widgets.Field{Name: "amount", Label: kit.Msg("web.recurring.form.amount"), Help: changed, Required: true},
				func(d draft) *money.Money { return d.Size }, func(d *draft, v *money.Money) { d.Size = v }, func(d draft) string { return d.Code }),
			selectInput(m, widgets.Field{Name: "cadence", Label: kit.Msg("web.recurring.form.often")},
				func(d draft) string { return string(d.Cadence) }, func(d *draft, v string) { setText(&d.Cadence, v); d.followNext() }, design.WordOptions("web.recurring.every.", rhythms...)),
			monthDay(m, 0, today),
			monthDay(m, 1, today),
			design.DayInput(m, widgets.Field{Name: "nextDue", Label: kit.Msg("web.recurring.form.next"), Required: true},
				func(d draft) time.Time { return d.NextDue }, func(d *draft, v time.Time) { d.NextDue = v; d.followNext() }),
			design.PickInput(m, widgets.Field{Name: "account", Label: account}, func(d draft) string { return d.AccountID }, func(d *draft, v string) { d.paidFrom(known.Accounts, v) },
				func(context.Context, draft) ([]kit.Option, error) { return optionsOf(known.Accounts), nil }),
			pays(ctx, m, known),
			design.ChoiceInput(m, widgets.Field{Name: "how", Label: kit.Msg("web.recurring.form.how"), Help: kit.Msg("web.recurring.form.howHelp"), Hidden: only(m, goesOut)},
				func(d draft) string { return d.How }, func(d *draft, v string) { d.How = v }, design.WordOptions("web.recurring.form.", bySelf, byThem, byApp)),
			design.SwitchInput(m, widgets.Field{Name: "books", Label: kit.Msg("web.recurring.form.app"), Hidden: only(m, comesIn)},
				func(d draft) bool { return d.How == byApp }, func(d *draft, v bool) { d.How = howOf(v, false) }),
		}
		return append(out, design.Fold(kit.Msg("web.recurring.form.more"), rare(m, known)...)...)
	}
}

// paysNone is the choice that a bill pays no debt. Nothing at all means that nobody has said.
const paysNone = "none"

// pays asks which loan or card a bill pays, and says in one line what that means. It is there when the
// household has a debt.
func pays(ctx context.Context, m *validate.TypedForm[draft], known recurring.Choices) widgets.FormField[draft] {
	choices := append([]kit.Option{{Value: "", Label: kit.Msg("web.recurring.form.pays.unsaid")}, {Value: paysNone, Label: kit.Msg("web.recurring.form.pays.none")}},
		optionsOf(known.Debts)...)
	return selectInput(m, widgets.Field{
		Name: "pays", Label: kit.Msg("web.recurring.item.debt"),
		Hidden: func(t *rx.Track, values func(string) string) bool {
			return len(known.Debts) == 0 || only(m, goesOut)(t, values)
		},
		Help: kit.Fn(func(t *rx.Track) string {
			design.Tongue(ctx)(t)
			now := m.Value(t)
			if i := slices.IndexFunc(known.Debts, func(c recurring.Choice) bool { return c.ID == now.PaysAccountID }); i >= 0 {
				debt := design.Named("debt", known.Debts[i].Name)
				if filled, err := now.filledIn(); err == nil {
					if asks, both := known.Beside(filled); both {
						return i18n.T(ctx, "web.recurring.form.pays.beside", debt, i18n.Str("amount", design.AmountText(asks)))
					}
				}
				return i18n.T(ctx, "web.recurring.form.pays.help", debt)
			}
			if now.PaysNoDebt {
				return ""
			}
			return i18n.T(ctx, "web.recurring.form.pays.ask")
		}),
	}, func(d draft) string {
		if d.PaysNoDebt {
			return paysNone
		}
		return d.PaysAccountID
	}, func(d *draft, v string) {
		d.PaysNoDebt = v == paysNone
		if d.PaysAccountID = v; d.PaysNoDebt {
			d.PaysAccountID = ""
		}
	}, choices)
}

// only hides a field from items that go the other way.
func only(m *validate.TypedForm[draft], way string) func(*rx.Track, func(string) string) bool {
	return func(t *rx.Track, _ func(string) string) bool { return m.Value(t).Way != way }
}

// rare are the fields most items do without.
func rare(m *validate.TypedForm[draft], known recurring.Choices) []widgets.FormField[draft] {
	return []widgets.FormField[draft]{
		design.PickInput(m, widgets.Field{Name: "category", Label: kit.Msg("web.recurring.item.category")},
			func(d draft) string { return d.CategoryID }, func(d *draft, v string) { d.CategoryID = v },
			func(_ context.Context, d draft) ([]kit.Option, error) {
				return categoriesForWay(known.Categories, d.Way), nil
			}),
		design.PickInput(m, widgets.Field{Name: "provider", Label: kit.Msg("web.recurring.form.company")},
			func(d draft) string { return d.Provider }, func(d *draft, v string) { d.Provider = v },
			func(context.Context, draft) ([]kit.Option, error) {
				out := make([]kit.Option, len(known.Companies))
				for i, name := range known.Companies {
					out[i] = kit.Option{Value: name, Label: kit.Lit(name)}
				}
				return out, nil
			}, design.Free),
		design.SwitchInput(m, widgets.Field{
			Name: "setAside", Label: kit.Msg("web.recurring.form.saveUp"), Help: kit.Msg("web.recurring.form.saveUpHelp"),
			Hidden: func(t *rx.Track, _ func(string) string) bool {
				now := m.Value(t)
				return now.Way == comesIn || now.Cadence != quarterly && now.Cadence != twiceAYear && now.Cadence != yearly
			},
		}, func(d draft) bool { return d.SetAside }, func(d *draft, v bool) { d.SetAside = v }),
	}
}

func categoryMatchesWay(categories []recurring.Choice, id, way string) bool {
	income := way == comesIn
	return slices.ContainsFunc(categories, func(c recurring.Choice) bool { return c.ID == id && c.Income == income })
}

func categoriesForWay(categories []recurring.Choice, way string) []kit.Option {
	income := way == comesIn
	var filtered []recurring.Choice
	for _, c := range categories {
		if c.Income == income {
			filtered = append(filtered, c)
		}
	}
	return optionsOf(filtered)
}
