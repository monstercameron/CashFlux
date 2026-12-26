// SPDX-License-Identifier: MIT

package planning

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// form adds a plan or changes one. A new one starts with the amount that was just tried.
func (p *planner) form(ctx context.Context, form planning.PlanForm, tried *planning.Tried, close func()) h.Node {
	o := design.EditorOpts[planning.PlanDraft]{
		Initial: form.PlanDraft, Close: close,
		Fields: func(model *validate.TypedForm[planning.PlanDraft]) []widgets.FormField[planning.PlanDraft] {
			return planFields(model, form)
		},
	}
	if form.ID == "" {
		o.Initial.ID = kernel.NewID()
		if tried != nil {
			o.Initial.Monthly = &tried.Less
		}
		o.SaveLabel, o.Saved, o.Save = kit.Msg("web.planning.form.add"), kit.Msg("web.planning.form.added"), p.area.AddPlan
		return design.Editor(ctx, o)
	}
	saving := func(stamp kernel.Stamp) func(context.Context, planning.PlanDraft) (kernel.Receipt, error) {
		return func(ctx context.Context, draft planning.PlanDraft) (kernel.Receipt, error) {
			return p.area.EditPlan(ctx, planning.PlanEdit{PlanDraft: draft, Stamp: stamp})
		}
	}
	o.SaveLabel, o.Saved, o.Save = kit.Msg("web.planning.form.save"), kit.Msg("web.planning.form.saved"), saving(form.Stamp)
	o.Reload = func(ctx context.Context) (planning.PlanDraft, func(context.Context, planning.PlanDraft) (kernel.Receipt, error), error) {
		newest, err := p.area.PlanForm(ctx, form.ID)
		return newest.PlanDraft, saving(newest.Stamp), err
	}
	return design.Editor(ctx, o)
}

// The words of a choice between more and less money.
const (
	keepMore  = "more"
	spendMore = "less"
)

func planFields(model *validate.TypedForm[planning.PlanDraft], form planning.PlanForm) []widgets.FormField[planning.PlanDraft] {
	type draft = planning.PlanDraft
	field := func(name, key string) widgets.Field {
		return widgets.Field{Name: name, Label: kit.Msg("web.planning.form." + key)}
	}
	household := func(draft) string { return form.Currency }
	name, from, to, own := field("name", "name"), field("from", "from"), field("to", "to"), field("amount", "amount")
	name.Required, from.Required, to.Required = true, true, true
	from.Help = kit.Msg("web.planning.form.monthHelp")
	own.Hidden = func(_ *rx.Track, values func(string) string) bool {
		return values("startsWith") != planning.StartAmount
	}
	fields := []widgets.FormField[draft]{
		design.TextInput(model, name, func(d draft) string { return d.Name }, func(d *draft, v string) { d.Name = v }),
		alwaysChoiceInput(model, field("startsWith", "starts"), func(d draft) string { return d.StartsWith }, func(d *draft, v string) { d.StartsWith = v }, startOptions(form.Starts)),
		design.AmountInput(model, own, func(d draft) *money.Money { return d.Amount }, func(d *draft, v *money.Money) { d.Amount = v }, household),
		design.DayInput(model, from, func(d draft) time.Time { return d.From }, func(d *draft, v time.Time) { d.From = v }),
		design.DayInput(model, to, func(d draft) time.Time { return d.To }, func(d *draft, v time.Time) { d.To = v }),
		design.ChoiceInput(model, field("spends", "monthly"), func(d draft) string {
			if d.Spends {
				return spendMore
			}
			return keepMore
		}, func(d *draft, v string) { d.Spends = v == spendMore }, []kit.Option{
			{Value: keepMore, Label: kit.Msg("web.planning.form.more")}, {Value: spendMore, Label: kit.Msg("web.planning.form.less")},
		}),
		design.AmountInput(model, field("monthly", "by"), func(d draft) *money.Money { return d.Monthly }, func(d *draft, v *money.Money) { d.Monthly = v }, household),
		design.EntriesInput(model, field("once", "once"), func(d draft) []planning.Once { return d.Once }, func(d *draft, v []planning.Once) { d.Once = v },
			func() planning.Once { return planning.Once{ID: kernel.NewID(), GoesOut: true} },
			func(line *validate.TypedForm[planning.Once]) []widgets.FormField[planning.Once] {
				return onceFields(line, form.Currency)
			},
			design.EntriesOpts[planning.Once]{
				Add: kit.Msg("web.planning.form.once.add"),
				RemoveLabel: func(ctx context.Context, number int) string {
					return i18n.T(ctx, "web.planning.form.once.remove", i18n.Int("number", number))
				},
			}),
	}
	return append(fields, design.Fold(kit.Msg("web.planning.form.rates"),
		design.PercentInput(model, field("growth", "growth"), func(d draft) *int { return d.Growth }, func(d *draft, v *int) { d.Growth = v }),
		design.PercentInput(model, field("return", "return"), func(d draft) *int { return d.Return }, func(d *draft, v *int) { d.Return = v }))...)
}

// alwaysChoiceInput renders radios for up to four options and a select without an empty
// placeholder when there are five or more, because startsWith always has a selected value.
func alwaysChoiceInput(m *validate.TypedForm[planning.PlanDraft], field widgets.Field, get func(planning.PlanDraft) string, set func(*planning.PlanDraft, string), opts []kit.Option) widgets.FormField[planning.PlanDraft] {
	if len(opts) <= 4 {
		return design.ChoiceInput(m, field, get, set, opts)
	}
	field.Kind, field.Options = widgets.FieldSelect, opts
	return design.TextInput(m, field, get, set)
}

// startOptions are what a plan can begin with.
func startOptions(starts []planning.Start) []kit.Option {
	options := []kit.Option{{Value: planning.StartHousehold, Label: kit.Msg("web.planning.form.household")}}
	for _, start := range starts {
		options = append(options, kit.Option{Value: start.AccountID, Label: kit.Msg("web.planning.form.account",
			i18n.Str("account", start.Name), i18n.Str("amount", design.AmountText(start.Balance)))})
	}
	return append(options, kit.Option{Value: planning.StartAmount, Label: kit.Msg("web.planning.form.other")})
}

// The words of a choice between the two directions of an amount.
const (
	goesOut = "out"
	comesIn = "in"
)

func onceFields(line *validate.TypedForm[planning.Once], currency string) []widgets.FormField[planning.Once] {
	type once = planning.Once
	field := func(name, key string) widgets.Field {
		return widgets.Field{Name: name, Label: kit.Msg("web.planning.form.once." + key), Required: true}
	}
	return []widgets.FormField[once]{
		design.TextInput(line, field("name", "name"), func(o once) string { return o.Name }, func(o *once, v string) { o.Name = v }),
		design.ChoiceInput(line, field("goesOut", "way"), func(o once) string {
			if o.GoesOut {
				return goesOut
			}
			return comesIn
		}, func(o *once, v string) { o.GoesOut = v == goesOut }, []kit.Option{
			{Value: goesOut, Label: kit.Msg("web.planning.form.once.out")}, {Value: comesIn, Label: kit.Msg("web.planning.form.once.in")},
		}),
		design.AmountInput(line, field("amount", "amount"), func(o once) *money.Money { return o.Amount }, func(o *once, v *money.Money) { o.Amount = v }, func(once) string { return currency }),
		design.DayInput(line, field("day", "day"), func(o once) time.Time { return o.Day }, func(o *once, v time.Time) { o.Day = v }),
	}
}
