// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// onlyFields ask for a condition: a figure, how to compare it and with what. A longer one is written
// as a formula.
func onlyFields(model flowModel, form workflows.Form) []flowField {
	type draft = workflows.Draft
	kindOf := func(name string) workflows.ValueKind {
		if at := slices.IndexFunc(form.Figures, func(f workflows.Compared) bool { return f.Name == name }); at >= 0 {
			return form.Figures[at].Kind
		}
		return workflows.Number
	}
	clause := func(d draft) workflows.Clause {
		if d.Only == nil {
			return workflows.Clause{}
		}
		return *d.Only
	}
	change := func(d *draft, do func(*workflows.Clause)) {
		now := clause(*d)
		do(&now)
		d.Only = &now
	}
	unlessKind := func(kinds ...workflows.ValueKind) func(*rx.Track, func(string) string) bool {
		return func(t *rx.Track, _ func(string) string) bool {
			only := model.Value(t).Only
			return only == nil || !slices.Contains(kinds, kindOf(only.Name))
		}
	}
	setIs := func(d *draft, v string) { change(d, func(c *workflows.Clause) { c.Is = workflows.Comparison(v) }) }
	return []flowField{
		design.PickInput(model, widgets.Field{Name: "only.name", Label: kit.Msg("web.studio.flow.only"), Help: kit.Msg("web.studio.flow.only.help")},
			func(d draft) string { return clause(d).Name },
			func(d *draft, v string) {
				if v == "" {
					d.Only = nil
					return
				}
				d.Only, d.Formula = &workflows.Clause{Name: v, Is: workflows.More}, ""
				if kindOf(v) == workflows.Words {
					d.Only.Is = workflows.Contains
				}
			}, func(ctx context.Context, d draft) ([]kit.Option, error) {
				var out []kit.Option
				for _, figure := range form.Figures {
					if !figure.OfTransaction || d.Start.Kind == workflows.StartTxnAdded {
						out = append(out, kit.Option{Value: figure.Name, Label: kit.Lit(comparedName(ctx, figure))})
					}
				}
				return out, nil
			}),
		design.ChoiceInput(model, widgets.Field{Name: "only.is", Label: kit.Msg("web.studio.flow.is"), Hidden: unlessKind(workflows.Amount, workflows.Number)},
			func(d draft) string { return string(clause(d).Is) }, setIs, design.WordOptions("web.studio.flow.compare.", workflows.More, workflows.Less, workflows.Equal)),
		design.ChoiceInput(model, widgets.Field{Name: "only.words", Label: kit.Msg("web.studio.flow.is"), Hidden: unlessKind(workflows.Words)},
			func(d draft) string { return string(clause(d).Is) }, setIs, design.WordOptions("web.studio.flow.compare.", workflows.Contains, workflows.Equal)),
		design.AmountInput(model, widgets.Field{Name: "only.amount", Label: kit.Msg("web.studio.flow.value"), Hidden: unlessKind(workflows.Amount)},
			func(d draft) *money.Money { return clause(d).Amount },
			func(d *draft, v *money.Money) { change(d, func(c *workflows.Clause) { c.Amount = v }) },
			func(draft) string { return form.Currency }),
		design.DecimalInput(model, widgets.Field{Name: "only.hundredths", Label: kit.Msg("web.studio.flow.value"), Hidden: unlessKind(workflows.Number)},
			func(d draft) *int64 {
				if now := clause(d).Hundredths; now != nil {
					return new(int64(*now))
				}
				return nil
			},
			func(d *draft, v *int64) {
				change(d, func(c *workflows.Clause) {
					c.Hundredths = nil
					if v != nil {
						c.Hundredths = new(int(*v))
					}
				})
			}, 2),
		design.TextInput(model, widgets.Field{Name: "only.text", Label: kit.Msg("web.studio.flow.value"), Hidden: unlessKind(workflows.Words)},
			func(d draft) string { return clause(d).Text },
			func(d *draft, v string) { change(d, func(c *workflows.Clause) { c.Text = v }) }),
		design.TextInput(model, widgets.Field{Name: "formula", Label: kit.Msg("web.studio.flow.formula"), Help: kit.Msg("web.studio.flow.formula.help", i18n.Str("currency", form.Currency)), Hidden: func(t *rx.Track, _ func(string) string) bool { return model.Value(t).Formula == "" }},
			func(d draft) string { return d.Formula }, func(d *draft, v string) { d.Formula = v }),
	}
}
