// SPDX-License-Identifier: MIT

package categories

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/app"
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
		Initial: form.Draft, Fields: p.fields(form), Save: p.area.Edit, Stored: true,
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
	storedEmpty := form.Draft.ID != "" && form.Draft.Icon == ""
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
		busy, wrong := rx.New(false), rx.New("")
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
		if form.CanAsk && storedEmpty {
			actions = append(actions, func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{
					Common:  kit.Common{ID: "glyph-suggest"},
					Label:   kit.Msg("web.categories.form.glyphSuggest"),
					Variant: kit.Secondary,
					Busy:    busy.Get,
					OnClick: func() { p.suggestGlyph(ctx, form.Draft.ID, b.Set, busy, wrong) },
				})
			})
		}
		return design.GlyphGrid(ctx, design.GlyphGridOpts{
			Label:   b.Label,
			Options: opts,
			Value:   b.Value.Get,
			Choose:  b.Set,
			Actions: func(ctx context.Context) h.Node {
				return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
					func(ctx context.Context) h.Node {
						return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, Items: actions})
					},
					func(ctx context.Context) h.Node {
						return h.If(func(t *rx.Track) bool { return wrong.Get(t) != "" }, func(ctx context.Context) h.Node {
							return design.Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneDanger, Text: kit.Fn(wrong.Get)})
						})
					},
				}})
			},
		})
	}
	return widgets.FormField[draft]{Field: field, Binding: widgets.BindTypedField(typed.StringAdapter(
		func(s string) (string, error) { return s, nil },
		func(s string) string { return s },
	))}
}

func (p *page) suggestGlyph(ctx context.Context, id string, set func(string), busy *rx.Signal[bool], wrong *rx.Signal[string]) {
	if busy.Peek() {
		return
	}
	busy.Set(true)
	wrong.Set("")
	app.Go(ctx, func(ctx context.Context) {
		offer, err := p.area.OfferIcons(ctx, []string{id})
		if err != nil || offer.Blocked != "" || offer.Agreed == "" {
			busy.Set(false)
			switch {
			case err != nil:
				wrong.Set(design.Use(ctx).Problem(err))
			case offer.Blocked != "":
				wrong.Set(i18n.T(ctx, "web.categories.icons.blocked."+string(offer.Blocked)))
			default:
				wrong.Set(i18n.T(ctx, "web.categories.form.glyphSuggestFailed"))
			}
			return
		}
		props, err := p.area.ProposeIcons(ctx, []string{id}, offer.Agreed)
		busy.Set(false)
		if err != nil {
			wrong.Set(design.Use(ctx).Problem(err))
			return
		}
		if len(props) > 0 {
			set(props[0].NewIcon)
		}
	})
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
