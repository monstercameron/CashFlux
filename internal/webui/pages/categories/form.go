// SPDX-License-Identifier: MIT

package categories

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

type draft = categories.Draft

// adding is the form for a new category. After saving it unfolds any parent categories and focuses the new row.
func (p *page) adding(ctx context.Context, form categories.Form) h.Node {
	form.Draft.ID = kernel.NewID()
	var added *draft
	save := func(ctx context.Context, d draft) (kernel.Receipt, error) {
		receipt, err := p.area.Add(ctx, d)
		if err == nil {
			cp := d
			added = &cp
		}
		return receipt, err
	}
	done := func() {
		if added == nil {
			p.close()
			return
		}
		d := *added
		added = nil
		var openIDs []string
		if d.PartOfID != "" {
			now, _ := p.data.Get(rx.Untracked())
			openIDs = append(ancestorsOf(now, d.PartOfID), d.PartOfID)
		}
		p.focusRow(d.ID)
		p.leaveAndUnfold(openIDs)
		p.data.Reload()
	}
	return design.Editor(ctx, design.EditorOpts[draft]{
		Initial: form.Draft, Fields: p.fields(form), Close: done, Save: save,
		SaveLabel: kit.Msg("web.categories.form.add"), Saved: kit.Msg("web.categories.did.add"),
	})
}

// editing is the form for a category that exists. It leads back to the category or list it was opened from.
func (p *page) editing(ctx context.Context, form categories.Form) h.Node {
	id := form.Draft.ID
	return design.Editor(ctx, design.EditorOpts[draft]{
		Initial: form.Draft, Fields: p.fields(form), Says: p.saysEdit, SaysAfter: "partOf", Save: p.area.Edit,
		Reload: func(ctx context.Context) (draft, func(context.Context, draft) (kernel.Receipt, error), error) {
			p.data.Reload()
			newest, err := p.area.Form(ctx, id, "")
			return newest.Draft, p.area.Edit, err
		},
		SaveLabel: kit.Msg("web.categories.form.save"), Saved: kit.Msg("web.categories.did.save"),
		Close: p.back,
	})
}

// saysEdit reports what saving the draft changes besides the category itself.
func (p *page) saysEdit(ctx context.Context, d draft) ([]design.Sentence, error) {
	found, err := p.area.TryEdit(ctx, d)
	if err != nil {
		return nil, err
	}
	var out []design.Sentence
	if len(found.Along) > 0 {
		key := "web.categories.form.withSpending"
		if d.Kind == categories.Income {
			key = "web.categories.form.withIncome"
		}
		out = append(out, design.SayCount(key, len(found.Along), design.Word("names", design.Listed(ctx, found.Along))))
	}
	out = append(out, saysDouble(ctx, found.Double)...)
	out = append(out, saysEarlier(ctx, found.Earlier)...)
	return append(out, saysTax(ctx, found.Tax)...), nil
}

func (p *page) fields(form categories.Form) func(*validate.TypedForm[draft]) []widgets.FormField[draft] {
	kinds := []kit.Option{
		{Value: string(categories.Spending), Label: kit.Msg("web.categories.spending")},
		{Value: string(categories.Income), Label: kit.Msg("web.categories.income")},
	}
	return func(m *validate.TypedForm[draft]) []widgets.FormField[draft] {
		out := []widgets.FormField[draft]{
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
			needField(m),
			p.glyphField(m, form),
		}
		return append(out, taxFields(m, form.TaxLines)...)
	}
}

func needField(m *validate.TypedForm[draft]) widgets.FormField[draft] {
	income := func(t *rx.Track, _ func(string) string) bool { return m.Value(t).Kind == categories.Income }
	opts := []kit.Option{
		{Value: string(categories.NeedAuto), Label: kit.Msg("web.categories.form.needAuto")},
		{Value: string(categories.NeedNeed), Label: kit.Msg("web.categories.form.needYes")},
		{Value: string(categories.NeedWant), Label: kit.Msg("web.categories.form.needNo")},
	}
	return design.ChoiceInput(m, widgets.Field{
		Name:   "need",
		Label:  kit.Msg("web.categories.form.need"),
		Help:   kit.Msg("web.categories.form.needHelp"),
		Hidden: income,
	}, func(d draft) string { return string(d.Need) }, func(d *draft, v string) { d.Need = categories.Need(v) }, opts)
}

func (p *page) glyphField(m *validate.TypedForm[draft], form categories.Form) widgets.FormField[draft] {
	field := widgets.Field{Name: "icon", Label: kit.Msg("web.categories.form.glyph"), Help: kit.Msg("web.categories.form.glyphHelp")}
	typed := validate.RegisterField(m, field.Name, rx.NewLens(
		func(d draft) string { return d.Icon },
		func(d *draft, v string) { d.Icon = v },
	))
	field.Render = func(ctx context.Context, b widgets.FieldBinding) h.Node {
		opts := make([]design.GlyphOption, len(form.Glyphs))
		for i, name := range form.Glyphs {
			opts[i] = design.GlyphOption{Name: name, Label: i18n.T(ctx, "web.categories.glyph."+name)}
		}
		smart := p.glyphAsk(form.Draft.ID, b.Set)
		actions := []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{
					Common:  kit.Common{ID: "glyph-auto"},
					Label:   kit.Msg("web.categories.form.glyphAuto"),
					Variant: kit.Outline,
					Pressed: func(t *rx.Track) bool { return b.Value.Get(t) == "" },
					OnClick: func() { b.Set("") },
				})
			},
		}
		if form.CanAsk {
			actions = append(actions, smart.button)
		}
		return design.GlyphGrid(ctx, design.GlyphGridOpts{
			Label:   b.Label,
			Help:    b.Help,
			Options: opts,
			Value:   b.Value.Get,
			Choose:  b.Set,
			Actions: func(ctx context.Context) h.Node {
				return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
					func(ctx context.Context) h.Node {
						return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, Items: actions})
					},
					smart.question,
				}})
			},
		})
	}
	return widgets.FormField[draft]{Field: field, Binding: widgets.BindTypedField(typed.StringAdapter(
		func(s string) (string, error) { return s, nil },
		func(s string) string { return s },
	))}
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
