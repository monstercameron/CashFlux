// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func field(name, key string) widgets.Field {
	return widgets.Field{Name: name, Label: kit.Msg("web.budgets.form." + key)}
}

// only hides a field from budgets it says nothing about.
func only(m *validate.TypedForm[draft], when func(draft) bool) func(*rx.Track, func(string) string) bool {
	return func(t *rx.Track, _ func(string) string) bool { return !when(m.Value(t)) }
}

func currencyOf(d draft) string { return d.Amount.Currency }

// fields are the three things a budget needs, and behind a heading what few people ask for.
func (f budgetForm) fields(m *validate.TypedForm[draft], adds bool) []widgets.FormField[draft] {
	category, amount := field("categories", "category"), field("amount", "amount")
	category.Help, amount.Required = kit.Msg("web.budgets.form.categoryHelp"), true
	main := func(d draft) string { return d.Main }
	setMain := func(d *draft, v string) { d.Main = v }
	pick := design.PickInput(m, category, main, setMain, f.offered, design.Free)
	if !adds {
		category.Help = kit.Text{}
		pick = design.PickInput(m, category, main, setMain, f.offered)
		amount.Help = kit.Msg("web.budgets.form.from", i18n.Str("day", f.from))
	}
	out := []widgets.FormField[draft]{
		pick,
		design.AmountInput(m, amount, func(d draft) *money.Money { return d.Limit }, func(d *draft, v *money.Money) { d.Limit = v }, currencyOf),
		design.ChoiceInput(m, field("period", "period"), func(d draft) string { return string(d.Period) }, func(d *draft, v string) { d.Period = budgets.Period(v) },
			options("period.", string(budgets.Weekly), string(budgets.EveryTwoWeeks), string(budgets.TwiceAMonth), string(budgets.Monthly), string(budgets.Quarterly), string(budgets.Yearly))),
	}
	return append(out, design.Fold(kit.Msg("web.budgets.form.more"), f.rare(m, adds)...)...)
}

func options(prefix string, words ...string) []kit.Option {
	out := make([]kit.Option, len(words))
	for i, word := range words {
		out[i] = kit.Option{Value: word, Label: kit.Msg("web.budgets." + prefix + word)}
	}
	return out
}

func choices(all []budgets.Choice) []kit.Option {
	out := make([]kit.Option, len(all))
	for i, choice := range all {
		out[i] = kit.Option{Value: choice.ID, Label: kit.Lit(choice.Name)}
	}
	return out
}

// offered are the categories a budget can count. Those of income are only for one that saves up.
func (f budgetForm) offered(_ context.Context, d draft) ([]kit.Option, error) {
	var out []kit.Option
	for _, choice := range f.Categories {
		if !choice.SavingOnly || d.Saving || choice.ID == d.Main {
			out = append(out, kit.Option{Value: choice.ID, Label: kit.Lit(choice.Name), Group: kit.Lit(choice.Parent)})
		}
	}
	return out, nil
}

func (f budgetForm) rare(m *validate.TypedForm[draft], adds bool) []widgets.FormField[draft] {
	name := field("name", "name")
	name.Help = kit.Msg("web.budgets.form.nameHelp")
	out := []widgets.FormField[draft]{
		design.TextInput(m, name, func(d draft) string { return d.Name }, func(d *draft, v string) { d.Name = v }),
		design.ListInput(m, field("also", "also"), func(d draft) []string { return d.Also }, func(d *draft, v []string) { d.Also = v }, f.others()),
	}
	if len(f.Tags) > 0 {
		out = append(out, design.ListInput(m, field("tags", "tags"), func(d draft) []string { return d.Tags }, func(d *draft, v []string) { d.Tags = v }, words(f.Tags)))
	}
	out = append(out, design.SwitchInput(m, field("saving", "saving"), func(d draft) bool { return d.Saving }, func(d *draft, v bool) { d.Saving = v }))
	if len(f.Members) > 1 {
		shared := kit.Option{Value: budgets.Shared, Label: kit.Msg("web.budgets.form.shared")}
		out = append(out, design.ChoiceInput(m, field("owner", "owner"), func(d draft) string { return d.OwnerID }, func(d *draft, v string) { d.OwnerID = v }, append([]kit.Option{shared}, choices(f.Members)...)))
	}
	if adds && len(f.Currencies) > 1 {
		out = append(out, design.ChoiceInput(m, field("currency", "currency"), currencyOf, func(d *draft, v string) {
			if d.Amount.Currency = v; d.Limit != nil {
				d.Limit = &money.Money{Amount: d.Limit.Amount, Currency: v}
			}
			if d.Target.Amount.Currency != "" {
				d.Target.Amount.Currency = v
			}
		}, words(f.Currencies)))
	}
	out = append(out, f.carrying(m)...)
	out = append(out, f.target(m)...)
	formula, note := field("formulaName", "formula"), field("note", "note")
	note.Kind = widgets.FieldTextarea
	out = append(out,
		design.ChoiceInput(m, field("method", "method"), func(d draft) string { return string(d.Method) }, func(d *draft, v string) { d.Method = budgets.Method(v) },
			append([]kit.Option{{Value: "", Label: kit.Msg("web.budgets.form.methodSame")}}, options("method.", string(budgets.Simple), string(budgets.ZeroBased), string(budgets.Envelope))...)),
		design.TextInput(m, formula, func(d draft) string { return d.FormulaName }, func(d *draft, v string) { d.FormulaName = v }),
		design.TextInput(m, note, func(d draft) string { return d.Note }, func(d *draft, v string) { d.Note = v }))
	own := make([]design.CustomField, len(f.Fields))
	for i, custom := range f.Fields {
		own[i] = design.CustomField{Key: custom.Key, Label: custom.Label, Kind: string(custom.Type), Options: custom.Options, Required: custom.Required}
	}
	return append(out, design.CustomInputs(m, own, func(d draft) map[string]any { return d.Custom }, func(d *draft, v map[string]any) { d.Custom = v })...)
}

// others are the categories a budget can count besides the main one.
func (f budgetForm) others() []kit.Option {
	out := make([]kit.Option, len(f.Categories))
	for i, choice := range f.Categories {
		out[i] = kit.Option{Value: choice.ID, Label: kit.Lit(choice.Name), Group: kit.Lit(choice.Parent)}
	}
	return out
}

func words(all []string) []kit.Option {
	out := make([]kit.Option, len(all))
	for i, word := range all {
		out[i] = kit.Option{Value: word, Label: kit.Lit(word)}
	}
	return out
}

func (f budgetForm) carrying(m *validate.TypedForm[draft]) []widgets.FormField[draft] {
	most := field("carryPeriods", "carryMax")
	most.Hidden = only(m, func(d draft) bool { return d.CarryOver })
	return []widgets.FormField[draft]{
		design.SwitchInput(m, field("carry", "carry"), func(d draft) bool { return d.CarryOver }, func(d *draft, v bool) { d.CarryOver = v }),
		design.NumberInput(m, most, func(d draft) *int {
			if d.CarryPeriods == 0 {
				return nil // no limit
			}
			return &d.CarryPeriods
		}, func(d *draft, v *int) {
			if d.CarryPeriods = 0; v != nil {
				d.CarryPeriods = *v
			}
		}),
	}
}

func (f budgetForm) target(m *validate.TypedForm[draft]) []widgets.FormField[draft] {
	kind := func(want budgets.TargetKind) func(draft) bool {
		return func(d draft) bool { return d.Target.Kind == want }
	}
	amount, day, goal := field("targetAmount", "targetAmount"), field("targetDate", "targetDate"), field("goal", "goal")
	amount.Hidden = only(m, func(d draft) bool { return d.Target.Kind != budgets.NoTarget && d.Target.GoalID == "" })
	day.Hidden = only(m, func(d draft) bool { return d.Target.Kind == budgets.ByDate && d.Target.GoalID == "" })
	goal.Hidden = only(m, kind(budgets.ByDate))
	return []widgets.FormField[draft]{
		design.ChoiceInput(m, field("target", "target"), func(d draft) string { return string(d.Target.Kind) }, func(d *draft, v string) { d.Target.Kind = budgets.TargetKind(v) },
			append([]kit.Option{{Value: "", Label: kit.Msg("web.budgets.target.none")}}, options("target.", string(budgets.RefillTo), string(budgets.SetAside), string(budgets.ByDate))...)),
		design.ChoiceInput(m, goal, func(d draft) string { return d.Target.GoalID }, func(d *draft, v string) { d.Target.GoalID = v },
			append([]kit.Option{{Value: "", Label: kit.Msg("web.budgets.form.noGoal")}}, choices(f.Goals)...)),
		design.AmountInput(m, amount, func(d draft) *money.Money {
			if d.Target.Amount.IsZero() {
				return nil
			}
			return &d.Target.Amount
		}, func(d *draft, v *money.Money) {
			if d.Target.Amount = (money.Money{}); v != nil {
				d.Target.Amount = *v
			}
		}, currencyOf),
		design.DayInput(m, day, func(d draft) time.Time { return d.Target.Date }, func(d *draft, v time.Time) { d.Target.Date = v }),
	}
}
