// SPDX-License-Identifier: MIT

package categories

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

type draft = categories.Draft

// adding is the form for a new category.
func (p *page) adding(ctx context.Context, form categories.Form) h.Node {
	form.Draft.ID = kernel.NewID()
	return design.Editor(ctx, design.EditorOpts[draft]{
		Initial: form.Draft, Fields: p.fields(form), Close: p.close, Save: p.area.Add,
		SaveLabel: kit.Msg("web.categories.form.add"), Saved: kit.Msg("web.categories.did.add"),
	})
}

// editing is the form for a category that exists. It leads back to the category.
func (p *page) editing(ctx context.Context, form categories.Form) h.Node {
	id := form.Draft.ID
	return design.Editor(ctx, design.EditorOpts[draft]{
		Initial: form.Draft, Fields: p.fields(form), Save: p.area.Edit,
		SaveLabel: kit.Msg("web.categories.form.save"), Saved: kit.Msg("web.categories.did.save"),
		Close: func() { p.open(panel{verb: openVerb, id: id}) },
	})
}

func (p *page) fields(form categories.Form) func(*validate.TypedForm[draft]) []widgets.FormField[draft] {
	kinds := []kit.Option{
		{Value: string(categories.Spending), Label: kit.Msg("web.categories.spending")},
		{Value: string(categories.Income), Label: kit.Msg("web.categories.income")},
	}
	return func(m *validate.TypedForm[draft]) []widgets.FormField[draft] {
		return append([]widgets.FormField[draft]{
			design.TextInput(m, widgets.Field{Name: "name", Label: kit.Msg("web.categories.form.name"), Required: true},
				func(d draft) string { return d.Name }, func(d *draft, v string) { d.Name = v }),
			design.ChoiceInput(m, widgets.Field{Name: "kind", Label: kit.Msg("web.categories.form.kind")},
				func(d draft) string { return string(d.Kind) },
				// What it was part of is of the other kind.
				func(d *draft, v string) { d.Kind, d.PartOfID = categories.Kind(v), "" }, kinds),
			design.PickInput(m, widgets.Field{Name: "partOf", Label: kit.Msg("web.categories.form.part"), Help: kit.Msg("web.categories.form.partHelp")},
				func(d draft) string { return d.PartOfID }, func(d *draft, v string) { d.PartOfID = v },
				func(ctx context.Context, d draft) ([]kit.Option, error) {
					return p.choices(ctx, categories.Ask{For: categories.PartOf, Kind: d.Kind, ID: d.ID})
				}),
		}, taxFields(m, form.TaxLines)...)
	}
}

// taxFields are folded away, and not there at all for income.
func taxFields(m *validate.TypedForm[draft], lines []categories.TaxLine) []widgets.FormField[draft] {
	options := []kit.Option{{Label: lineName(categories.TaxLine{})}}
	for _, line := range lines {
		options = append(options, kit.Option{Value: line.Key, Label: lineName(line)})
	}
	income := func(t *rx.Track, _ func(string) string) bool { return m.Value(t).Kind == categories.Income }
	out := design.Fold(kit.Msg("web.categories.one.taxes"),
		design.SwitchInput(m, widgets.Field{Name: "deductible", Label: kit.Msg("web.categories.tax.is"), Hidden: income},
			func(d draft) bool { return d.Deductible }, func(d *draft, v bool) { d.Deductible = v }),
		design.ChoiceInput(m, widgets.Field{Name: "taxLine", Label: kit.Msg("web.categories.tax.line"), Help: kit.Msg("web.categories.tax.lineHelp"),
			Hidden: func(t *rx.Track, _ func(string) string) bool {
				return !m.Value(t).Deductible || m.Value(t).Kind == categories.Income
			}},
			func(d draft) string { return d.TaxLine }, func(d *draft, v string) { d.TaxLine = v }, options))
	out[0].Hidden = income
	return out
}
