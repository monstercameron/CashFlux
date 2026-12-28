// SPDX-License-Identifier: MIT

package household

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

type (
	costDraft = household.CostDraft
	costField = widgets.FormField[costDraft]
	costModel = *validate.TypedForm[costDraft]
)

// costForm splits a cost, or changes one.
func (p *page) costForm(ctx context.Context, at panel, form household.CostForm) h.Node {
	o := design.EditorOpts[costDraft]{Initial: form.Edit.CostDraft, Fields: p.costFields(ctx, form), Close: p.close}
	if at.split {
		o.Initial = p.filledIn(o.Initial, form.People, form.Currencies)
		o.Save, o.SaveLabel, o.Saved = p.area.Split, kit.Msg("web.household.form.split"), kit.Msg("web.household.form.done")
		return design.Editor(ctx, o)
	}
	o.Save, o.SaveLabel, o.Saved = p.saveCost(form.Edit.Stamp), kit.Msg("web.household.form.save"), kit.Msg("web.household.form.saved")
	o.Reload = func(ctx context.Context) (costDraft, func(context.Context, costDraft) (kernel.Receipt, error), error) {
		newest, err := p.area.CostForm(ctx, at.id)
		return newest.Edit.CostDraft, p.saveCost(newest.Edit.Stamp), err
	}
	return design.Editor(ctx, o)
}

func (p *page) saveCost(stamp kernel.Stamp) func(context.Context, costDraft) (kernel.Receipt, error) {
	return func(ctx context.Context, draft costDraft) (kernel.Receipt, error) {
		return p.area.EditCost(ctx, household.CostEdit{CostDraft: draft, Stamp: stamp})
	}
}

// filledIn is a new cost with what the address already knows about it. Words nobody can read count
// as left out.
func (p *page) filledIn(draft costDraft, people []household.Who, currencies []string) costDraft {
	draft.ID, draft.What = kernel.NewID(), p.rc.PeekQuery(titleKey)
	if code := p.rc.PeekQuery(currencyKey); code != "" && slices.Contains(currencies, code) {
		draft.Currency = code
	}
	if amount, err := money.ParseMinor(p.rc.PeekQuery(amountKey), currency.Decimals(draft.Currency)); err == nil {
		draft.Amount = new(money.New(amount, draft.Currency))
	}
	if day, err := time.Parse(time.DateOnly, p.rc.PeekQuery(dayKey)); err == nil {
		draft.Day = day
	}
	if txnID := p.rc.PeekQuery(transactionKey); txnID != "" {
		draft.TransactionID = txnID
		// When splitting a payment, leave payer empty unless the payment's account has a single owner.
		draft.PayerID = ""
	}
	if payer := p.rc.PeekQuery(payerKey); payer != "" && slices.ContainsFunc(people, func(w household.Who) bool { return w.ID == payer }) {
		draft.PayerID = payer
	}
	return draft
}

// alwaysChoiceInput renders radios for up to four options and a dropdown with no empty placeholder
// for five or more.
func alwaysChoiceInput(m costModel, field widgets.Field, get func(costDraft) string, set func(*costDraft, string), opts []kit.Option) costField {
	if len(opts) <= 4 {
		return design.ChoiceInput(m, field, get, set, opts)
	}
	field.Kind, field.Options = widgets.FieldSelect, opts
	return design.TextInput(m, field, get, set)
}

func (p *page) costFields(ctx context.Context, form household.CostForm) func(costModel) []costField {
	people := make([]kit.Option, len(form.People))
	for i, person := range form.People {
		people[i] = kit.Option{Value: person.ID, Label: kit.Lit(name(ctx, person))}
	}
	ways := []kit.Option{{Value: string(household.Equally), Label: kit.Msg("web.household.form.equal")}, {Value: string(household.ByParts), Label: kit.Msg("web.household.form.byParts")}}
	if form.AsSaved {
		ways = append(ways, kit.Option{Value: string(household.AsSaved), Label: kit.Msg("web.household.form.asSaved")})
	}
	return func(m costModel) []costField {
		out := []costField{
			design.AmountInput(m, widgets.Field{Name: "amount", Label: kit.Msg("web.household.form.amount"), Help: kit.Msg("web.household.form.amount.help"), Required: true},
				func(d costDraft) *money.Money { return d.Amount }, func(d *costDraft, v *money.Money) { d.Amount = v }, func(d costDraft) string { return d.Currency }),
			design.ChoiceInput(m, widgets.Field{Name: "payerId", Label: kit.Msg("web.household.form.payer"), Required: true},
				func(d costDraft) string { return d.PayerID }, func(d *costDraft, v string) { d.PayerID = v }, people),
			design.ListInput(m, widgets.Field{Name: "sharedBy", Label: kit.Msg("web.household.form.shared"), Required: true},
				func(d costDraft) []string { return d.SharedBy }, func(d *costDraft, v []string) { d.SharedBy = v }, people),
			design.ChoiceInput(m, widgets.Field{Name: "how", Label: kit.Msg("web.household.form.how")},
				func(d costDraft) string { return string(d.How) }, func(d *costDraft, v string) { d.How = household.Division(v) }, ways),
		}
		for _, person := range form.People {
			out = append(out, partsField(ctx, m, person))
		}
		result := widgets.Field{Name: "result", Label: kit.Msg("web.household.form.result"), Span: -1, Render: func(ctx context.Context, _ widgets.FieldBinding) h.Node { return p.result(ctx, m) }}
		return append(append(out, costField{Field: result}), design.Fold(kit.Msg("web.household.form.fold"), detailFields(m, form.Currencies)...)...)
	}
}

// partsField asks how many parts a person bears. It is there while they share a cost by parts.
func partsField(ctx context.Context, m costModel, person household.Who) costField {
	return design.NumberInput(m, widgets.Field{
		Name: "parts." + person.ID, Label: kit.Msg("web.household.form.partsOf", i18n.Str("name", name(ctx, person))), Placeholder: kit.Lit("1"),
		Hidden: func(t *rx.Track, _ func(string) string) bool {
			d := m.Value(t)
			return d.How != household.ByParts || !slices.Contains(d.SharedBy, person.ID)
		},
	}, func(d costDraft) *int { return d.Parts[person.ID] }, func(d *costDraft, v *int) { d.Parts = withPart(d.Parts, person.ID, v) })
}

// withPart returns the parts with one of them changed. The record as the form opened shares the map.
func withPart(before map[string]*int, personID string, part *int) map[string]*int {
	after := maps.Clone(before)
	if after == nil {
		after = map[string]*int{}
	}
	if delete(after, personID); part != nil {
		after[personID] = part
	}
	if len(after) == 0 {
		return nil
	}
	return after
}

func detailFields(m costModel, currencies []string) []costField {
	out := []costField{
		design.TextInput(m, widgets.Field{Name: "what", Label: kit.Msg("web.household.form.what")},
			func(d costDraft) string { return d.What }, func(d *costDraft, v string) { d.What = v }),
		design.DayInput(m, dayField(), func(d costDraft) time.Time { return d.Day }, func(d *costDraft, v time.Time) { d.Day = v }),
	}
	if len(currencies) < 2 {
		return out
	}
	options := make([]kit.Option, len(currencies))
	for i, code := range currencies {
		options[i] = kit.Option{Value: code, Label: kit.Lit(code)}
	}
	return append(out, alwaysChoiceInput(m, widgets.Field{Name: "currency", Label: kit.Msg("web.household.form.currency")},
		func(d costDraft) string { return d.Currency }, func(d *costDraft, v string) { d.Currency = v }, options))
}

func dayField() widgets.Field {
	return widgets.Field{Name: "day", Label: kit.Msg("web.household.form.day"), Help: kit.Msg("web.household.form.day.help")}
}

// restBeforeParts is how long the form stays as it is before the parts are worked out again.
const restBeforeParts = 300 * time.Millisecond

// result shows what each person would bear, as soon as the cost could be saved. Until the newest
// answer is there, the one before it stays.
func (p *page) result(ctx context.Context, m costModel) h.Node {
	found := rx.NewResource(ctx, func(ctx context.Context) ([]household.Part, error) {
		out, err := p.area.Parts(ctx, m.Peek())
		if errors.Is(err, kernel.ErrInvalid) {
			return nil, nil // the fields say what is wrong once somebody saves
		}
		return out, err
	}, rx.WithKeepPrevious[[]household.Part]())
	design.Loading(ctx, found.IsLoading)
	ask := rx.Debounce(ctx, restBeforeParts, found.Refetch)
	rx.WatchSync(ctx, func(t *rx.Track) { m.Value(t); ask() })
	now := func(t *rx.Track) []household.Part { all, _ := found.Data(t); return all }
	some := func(t *rx.Track) bool { return len(now(t)) > 0 }
	return h.Div(h.Aria("live", "polite"), h.If(some, func(ctx context.Context) h.Node {
		return design.Panel(ctx, widgets.PanelOpts{
			Title: kit.Msg("web.household.form.result"), HeadingLevel: 3, Variant: widgets.PanelFilled, Padding: widgets.PaddingSm, Body: again(now, parts),
		})
	}))
}

// payForm records a payment of another amount or on another day.
func (p *page) payForm(ctx context.Context, debt household.Debt) h.Node {
	type draft = household.PaymentDraft
	return design.Editor(ctx, design.EditorOpts[draft]{
		Initial: draft{DebtID: debt.ID, Amount: &debt.Amount}, Close: p.close,
		Save: p.area.Pay, SaveLabel: kit.Msg("web.household.pay.save"), Saved: kit.Msg("web.household.paid.done"),
		Fields: func(m *validate.TypedForm[draft]) []widgets.FormField[draft] {
			return []widgets.FormField[draft]{
				design.AmountInput(m, widgets.Field{Name: "amount", Label: kit.Msg("web.household.form.amount"), Required: true},
					func(d draft) *money.Money { return d.Amount }, func(d *draft, v *money.Money) { d.Amount = v }, func(draft) string { return debt.Amount.Currency }),
				design.DayInput(m, dayField(), func(d draft) time.Time { return d.Day }, func(d *draft, v time.Time) { d.Day = v }),
			}
		},
	})
}
