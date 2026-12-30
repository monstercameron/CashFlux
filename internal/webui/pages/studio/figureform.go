// SPDX-License-Identifier: MIT

package studio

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
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// restBeforeTrying is how long somebody pauses before what they made is worked out.
const restBeforeTrying = 300 * time.Millisecond

// figureForm adds a figure, on its own or from a built-in one, or changes one of the household's.
func (p *page) figureForm(ctx context.Context, asked address) h.Node {
	name := asked.edit
	if name == "" {
		name = asked.figure
	}
	data := design.Read(ctx, p.read(name))
	return design.Load(ctx, design.LoadOpts[opened]{Data: data, Lines: 6, View: func(ctx context.Context, _ rx.Getter[opened]) h.Node {
		// What the figure comes to is asked for below its formula.
		alike := func(a, b opened) bool {
			return a.missing == b.missing && a.CanEdit == b.CanEdit && a.Stamp == b.Stamp && figureDraft(ctx, a.FigureDetails) == figureDraft(ctx, b.FigureDetails)
		}
		return design.Anew(ctx, follow(ctx, p, data, asked), alike, func(ctx context.Context, from opened) h.Node {
			switch {
			case from.missing:
				return design.Gone(ctx, p.close)
			case name != "" && !from.CanEdit:
				return p.onlyLooking(ctx)
			}
			return p.figureEditor(ctx, asked, from)
		})
	}})
}

// figureEditor is the form with what this figure has now.
func (p *page) figureEditor(ctx context.Context, asked address, from opened) h.Node {
	draft := figureDraft(ctx, from.FigureDetails)
	if asked.edit == "" {
		draft.Name = ""
		if asked.figure != "" {
			draft.Title = i18n.T(ctx, "web.studio.figure.yours", i18n.Str("name", draft.Title))
		}
	}
	if draft.Formula == "" {
		draft.Formula = from.Name // one that is read from the records is worked out from itself
	}
	editor := design.EditorOpts[studio.FigureDraft]{
		Title: kit.Msg("web.studio.figure.new"), Initial: draft, Fields: p.figureFields, Close: p.close,
		SaveLabel: kit.Msg("web.studio.figure.save"), Saved: kit.Msg("web.studio.figure.saved"),
		Save: p.Made.AddFigure, History: true,
	}
	if asked.edit != "" {
		p.changesFigure(&editor, from)
	}
	return design.Editor(ctx, editor)
}

// changesFigure makes the form one for a figure that is there.
func (p *page) changesFigure(editor *design.EditorOpts[studio.FigureDraft], from opened) {
	editor.Title = kit.Msg("web.studio.figure.edit")
	editor.Save = p.replacesFigure(from.Stamp)
	editor.Reload = func(ctx context.Context) (studio.FigureDraft, func(context.Context, studio.FigureDraft) (kernel.Receipt, error), error) {
		newest, err := p.Made.Figure(ctx, from.Name)
		return figureDraft(ctx, newest), p.replacesFigure(newest.Stamp), err
	}
	editor.RemoveLabel, editor.Removed = kit.Msg("web.studio.figure.remove"), kit.Msg("web.studio.figure.deleted")
	editor.Remove = func(ctx context.Context) (kernel.Receipt, error) { return p.Made.RemoveFigure(ctx, from.Name) }
}

func (p *page) figureFields(model *validate.TypedForm[studio.FigureDraft]) []widgets.FormField[studio.FigureDraft] {
	type draft = studio.FigureDraft
	fields := []widgets.FormField[draft]{
		design.TextInput(model, widgets.Field{Name: "title", Label: kit.Msg("web.studio.figure.called"), Required: true, MaxLength: 60},
			func(d draft) string { return d.Title }, func(d *draft, v string) { d.Title = v }),
		design.FormulaInput(model, widgets.Field{Name: "formula", Label: kit.Msg("web.studio.figure.formula"), Help: kit.Msg("web.studio.figure.formula.help"), Required: true},
			func(d draft) string { return d.Formula }, func(d *draft, v string) { d.Formula = v }, p.figureNames, p.comesTo),
		{Field: widgets.Field{Name: "counts", Label: kit.Msg("web.studio.counts"), Render: func(ctx context.Context, _ widgets.FieldBinding) h.Node { return p.formulaCounts(ctx, model) }}},
		design.ChoiceInput(model, widgets.Field{Name: "shown", Label: kit.Msg("web.studio.figure.shown"), Help: kit.Msg("web.studio.figure.shown.help")},
			func(d draft) string { return string(d.Shown) }, func(d *draft, v string) { d.Shown = studio.ValueKind(v) }, shownAs()),
	}
	return append(fields, design.TextInput(model, widgets.Field{Name: "about", Label: kit.Msg("web.studio.figure.about")},
		func(d draft) string { return d.About }, func(d *draft, v string) { d.About = v }))
}

// shownAs are the ways to show a value that is no amount.
func shownAs() []kit.Option {
	return []kit.Option{
		{Value: string(studio.Number), Label: kit.Msg("web.studio.figure.number")},
		{Value: string(studio.Percent), Label: kit.Msg("web.studio.figure.percent")},
		{Value: string(studio.InMonths), Label: kit.Msg("web.studio.figure.months")},
		{Value: string(studio.InDays), Label: kit.Msg("web.studio.figure.days")},
	}
}

// figureNames are all figures to search in while a formula is written, each with what it counts.
func (p *page) figureNames(ctx context.Context) ([]widgets.ExpressionIdentifier, error) {
	found, err := p.Made.Figures(ctx, "")
	var out []widgets.ExpressionIdentifier
	for _, group := range found.Groups {
		for _, figure := range group.Figures {
			out = append(out, widgets.ExpressionIdentifier{
				ID: figure.Name, Name: figure.Name, Group: i18n.T(ctx, "web.studio.subject."+string(group.Subject)), Description: kit.Lit(labelText(ctx, figure.Title)),
			})
		}
	}
	return out, err
}

// comesTo is what the formula gives now, as it would be shown.
func (p *page) comesTo(ctx context.Context, draft studio.FigureDraft) (design.FormulaCheck, error) {
	now, err := p.Made.Check(ctx, draft.Formula)
	if err != nil || now.Problem != nil || now.Value == nil {
		return design.FormulaCheck{Problem: now.Problem}, err
	}
	value := *now.Value
	if value.Kind != studio.Amount && value.Kind != studio.YesNo {
		value.Kind = draft.Shown
	}
	return design.FormulaCheck{Result: kit.Msg("web.studio.figure.now", i18n.Str("value", sumText(ctx, value, now.Missing)))}, nil
}

// formulaCounts explains the figures in a formula once typing rests.
func (p *page) formulaCounts(ctx context.Context, model *validate.TypedForm[studio.FigureDraft]) h.Node {
	formula := rx.New(model.Peek().Formula)
	rest := rx.Debounce(ctx, restBeforeTrying, func() { formula.Set(model.Peek().Formula) })
	rx.WatchSync(ctx, func(t *rx.Track) { model.Value(t); rest() })
	return p.counts(ctx, formula.Get, func(ctx context.Context) ([]counted, error) { return p.countedBy(ctx, formula.Peek()) })
}

// replacesFigure saves a figure over the one with this stamp.
func (p *page) replacesFigure(stamp kernel.Stamp) func(context.Context, studio.FigureDraft) (kernel.Receipt, error) {
	return func(ctx context.Context, draft studio.FigureDraft) (kernel.Receipt, error) {
		return p.Made.EditFigure(ctx, studio.FigureEdit{FigureDraft: draft, Stamp: stamp})
	}
}

// figureDraft is a figure as its form has it.
func figureDraft(ctx context.Context, from studio.FigureDetails) studio.FigureDraft {
	out := studio.FigureDraft{Name: from.Name, Title: labelText(ctx, from.Title), Formula: from.Formula, Shown: from.Shown, About: from.About.Text}
	if out.Shown == "" {
		out.Shown = studio.Number
	}
	return out
}
