// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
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
	return design.Load(ctx, design.LoadOpts[opened]{Data: data, Lines: 6, View: func(ctx context.Context, now rx.Getter[opened]) h.Node {
		from := now(rx.Untracked())
		if from.missing {
			return design.Gone(ctx, p.close)
		}
		title := labelText(ctx, from.Title)
		if asked.edit == "" && name != "" {
			title = i18n.T(ctx, "web.studio.figure.yours", i18n.Str("name", title))
		}
		draft := studio.FigureDraft{Title: title, Formula: from.Formula, Shown: from.Shown, About: from.About.Text}
		if draft.Shown == "" {
			draft.Shown = studio.Number
		}
		if draft.Formula == "" {
			draft.Formula = from.Name // one that is read from the records is worked out from itself
		}
		editor := design.EditorOpts[studio.FigureDraft]{
			Title: kit.Msg("web.studio.figure.new"), Initial: draft, Fields: p.figureFields, Close: p.close,
			SaveLabel: kit.Msg("web.studio.figure.save"), Saved: kit.Msg("web.studio.figure.saved"),
			Save: p.area.AddFigure,
		}
		if asked.edit != "" {
			editor.Initial.Name = from.Name
			p.changesFigure(&editor, from)
		}
		return design.Editor(ctx, editor)
	}})
}

// changesFigure makes the form one for a figure that is there.
func (p *page) changesFigure(editor *design.EditorOpts[studio.FigureDraft], from opened) {
	editor.Title = kit.Msg("web.studio.figure.edit")
	editor.Save = func(ctx context.Context, draft studio.FigureDraft) (kernel.Receipt, error) {
		return p.area.EditFigure(ctx, studio.FigureEdit{FigureDraft: draft, Stamp: from.Stamp})
	}
	editor.RemoveLabel, editor.Removed = kit.Msg("web.studio.figure.remove"), kit.Msg("web.studio.figure.deleted")
	editor.Remove = func(ctx context.Context) (kernel.Receipt, error) { return p.area.RemoveFigure(ctx, from.Name) }
}

func (p *page) figureFields(model *validate.TypedForm[studio.FigureDraft]) []widgets.FormField[studio.FigureDraft] {
	type draft = studio.FigureDraft
	fields := []widgets.FormField[draft]{
		design.TextInput(model, widgets.Field{Name: "title", Label: kit.Msg("web.studio.figure.called"), Required: true, MaxLength: 60},
			func(d draft) string { return d.Title }, func(d *draft, v string) { d.Title = v }),
		design.TextInput(model, widgets.Field{Name: "formula", Label: kit.Msg("web.studio.figure.formula"), Help: kit.Msg("web.studio.figure.formula.help"), Kind: widgets.FieldTextarea, Required: true},
			func(d draft) string { return d.Formula }, func(d *draft, v string) { d.Formula = v }),
		{Field: widgets.Field{Name: "now", Label: kit.Msg("web.studio.figure.result"), Render: func(ctx context.Context, _ widgets.FieldBinding) h.Node { return p.result(ctx, model) }}},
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
	}
}

// result says what the formula gives now, while it is typed, and is read out when it changes.
func (p *page) result(ctx context.Context, model *validate.TypedForm[studio.FigureDraft]) h.Node {
	formula := rx.New(model.Peek().Formula)
	rest := rx.Debounce(ctx, restBeforeTrying, func() { formula.Set(model.Peek().Formula) })
	rx.WatchSync(ctx, func(t *rx.Track) { model.Value(t); rest() })
	checked := design.ReadBy(ctx, formula.Get, p.area.Check)
	text := func(t *rx.Track) string {
		now, _ := checked.Get(t)
		switch {
		case now.Problem != nil:
			return problemText(ctx, now.Problem)
		case now.Value == nil:
			return i18n.T(ctx, "web.studio.figure.pages")
		}
		value := *now.Value
		if value.Kind != studio.Amount && value.Kind != studio.YesNo {
			value.Kind = model.Value(t).Shown
		}
		return i18n.T(ctx, "web.studio.figure.now", i18n.Str("value", valueText(ctx, value)))
	}
	return h.Div(h.P(ds.Prose, h.Aria("live", "polite"), h.Text(text)), partRows(ctx, design.Field(checked, func(c studio.Checked) []studio.FigurePart { return c.Parts })))
}
