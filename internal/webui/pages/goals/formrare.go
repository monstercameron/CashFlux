// SPDX-License-Identifier: MIT

package goals

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// rare are the fields few people need.
func (f goalForm) rare(ctx context.Context, m *validate.TypedForm[goals.Draft]) []widgets.FormField[goals.Draft] {
	saves := unless(m, goals.Money)
	out := []widgets.FormField[goals.Draft]{
		design.AmountInput(m, widgets.Field{Name: "monthly", Label: kit.Msg("web.goals.form.gets"), Help: kit.Msg("web.goals.form.getsHelp"), Hidden: saves},
			func(d goals.Draft) *money.Money { return d.Monthly }, func(d *goals.Draft, v *money.Money) { d.Monthly = v }, currencyOf),
	}
	if places := f.places(); len(places) > 1 {
		out = append(out, design.ChoiceInput(m, widgets.Field{Name: "account", Label: kit.Msg("web.goals.form.account"), Hidden: saves},
			func(d goals.Draft) string { return d.AccountID }, func(d *goals.Draft, v string) { d.AccountID = v },
			places))
	}
	out = append(out, f.measured(m)...)
	if len(f.Members) > 1 {
		out = append(out, design.ChoiceInput(m, widgets.Field{Name: "owner", Label: kit.Msg("web.goals.form.owner")},
			func(d goals.Draft) string { return d.OwnerID }, func(d *goals.Draft, v string) { d.OwnerID = v },
			choiceOptions(f.Members, kit.Option{Value: goals.Shared, Label: kit.Msg("web.goals.form.shared")})))
	}
	out = append(out, design.PercentInput(m, widgets.Field{Name: "growth", Label: kit.Msg("web.goals.form.growth"), Help: f.growthHelp(ctx), Hidden: saves},
		func(d goals.Draft) *int { return d.Growth }, func(d *goals.Draft, v *int) { d.Growth = v }))
	if f.adds && len(f.Currencies) > 1 {
		out = append(out, f.currency(m, saves))
	}
	out = append(out,
		design.PickInput(m, widgets.Field{Name: "category", Label: kit.Msg("web.goals.form.spendsFrom"), Help: kit.Msg("web.goals.form.spendsHelp"), Hidden: saves},
			func(d goals.Draft) string { return d.CategoryID }, func(d *goals.Draft, v string) { d.CategoryID = v },
			func(context.Context, goals.Draft) ([]kit.Option, error) {
				return choiceOptions(f.Categories, kit.Option{Label: kit.Msg("web.goals.form.noCategory")}), nil
			}),
		design.TextInput(m, widgets.Field{Name: "note", Label: kit.Msg("web.goals.form.note"), Kind: widgets.FieldTextarea},
			func(d goals.Draft) string { return d.Note }, func(d *goals.Draft, v string) { d.Note = v }))
	return append(out, f.own(m)...)
}

// growthHelp stands beside the growth, and warns there when the day is close.
func (f goalForm) growthHelp(ctx context.Context) kit.Text {
	return kit.Fn(func(t *rx.Track) string {
		if f.risky.Get(t) {
			return i18n.T(ctx, "web.goals.form.growthRisk")
		}
		return i18n.T(ctx, "web.goals.form.growthHelp")
	})
}

func (f goalForm) currency(m *validate.TypedForm[goals.Draft], hidden func(*rx.Track, func(string) string) bool) widgets.FormField[goals.Draft] {
	options := make([]kit.Option, len(f.Currencies))
	for i, code := range f.Currencies {
		options[i] = kit.Option{Value: code, Label: kit.Lit(code)}
	}
	return design.ChoiceInput(m, widgets.Field{Name: "currency", Label: kit.Msg("web.goals.form.currency"), Hidden: hidden},
		currencyOf, func(d *goals.Draft, v string) { d.Currency = v }, options)
}

// measured asks how a goal is measured, and what goes with the answer.
func (f goalForm) measured(m *validate.TypedForm[goals.Draft]) []widgets.FormField[goals.Draft] {
	var measures, rhythms []kit.Option
	for _, measure := range []goals.Measure{goals.Money, goals.Steps, goals.Once, goals.Checks} {
		measures = append(measures, kit.Option{Value: string(measure), Label: kit.Msg("web.goals.measure." + string(measure))})
	}
	for _, rhythm := range []goals.Rhythm{goals.Weekly, goals.EveryTwoWeeks, goals.Monthly, goals.Quarterly, goals.Yearly} {
		rhythms = append(rhythms, kit.Option{Value: string(rhythm), Label: kit.Msg("web.goals.rhythm." + string(rhythm))})
	}
	checks := unless(m, goals.Checks)
	return []widgets.FormField[goals.Draft]{
		design.ChoiceInput(m, widgets.Field{Name: "measure", Label: kit.Msg("web.goals.form.measure")},
			func(d goals.Draft) string { return string(d.Measure) }, func(d *goals.Draft, v string) { d.Measure = goals.Measure(v) }, measures),
		design.NumberInput(m, widgets.Field{Name: "count", Label: kit.Msg("web.goals.form.count"), Required: true, Hidden: checks},
			func(d goals.Draft) *int { return d.Count }, func(d *goals.Draft, v *int) { d.Count = v }),
		design.ChoiceInput(m, widgets.Field{Name: "rhythm", Label: kit.Msg("web.goals.form.rhythm"), Hidden: checks},
			func(d goals.Draft) string { return string(d.Rhythm) }, func(d *goals.Draft, v string) { d.Rhythm = goals.Rhythm(v) }, rhythms),
	}
}

// own are the fields the household made up.
func (f goalForm) own(m *validate.TypedForm[goals.Draft]) []widgets.FormField[goals.Draft] {
	fields := make([]design.CustomField, len(f.Fields))
	for i, def := range f.Fields {
		fields[i] = design.CustomField{Key: def.Key, Label: def.Label, Kind: string(def.Type), Options: def.Options, Required: def.Required}
	}
	return design.CustomInputs(m, fields, func(d goals.Draft) map[string]any { return d.Custom }, func(d *goals.Draft, v map[string]any) { d.Custom = v })
}
