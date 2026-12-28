// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

type (
	stepModel = *validate.TypedForm[studio.Step]
	stepField = widgets.FormField[studio.Step]
	hides     = func(*rx.Track, func(string) string) bool
)

// everyStep is what a step can do, in the order it is offered.
var everyStep = []studio.StepKind{studio.Take, studio.Keep, studio.AddUp, studio.Work, studio.Choose, studio.Show, studio.Join, studio.Button}

// What a step can start with besides records.
const (
	fromFigure = "figure"
	fromChart  = "chart"
)

// canBeSteps reports that a tile of this kind can be taken apart into steps.
func canBeSteps(kind studio.Kind) bool {
	return kind == studio.Figure || kind == studio.Records || kind == studio.Chart
}

// stepsInput is the list of the steps of a tile. Each says what comes out of it.
func (p *page) stepsInput(ctx context.Context, model tileModel, form studio.Form) tileField {
	return design.EntriesInput(model, widgets.Field{Name: "steps", Label: kit.Msg("web.studio.steps"), Help: kit.Msg("web.studio.steps.help")},
		func(d studio.Draft) []studio.Step { return d.Steps }, func(d *studio.Draft, v []studio.Step) { d.Steps = v },
		func() studio.Step { return filled(studio.Step{ID: freeStep(model.Peek().Steps), Kind: studio.Keep}) },
		func(one stepModel) []stepField { return p.stepFields(ctx, one, model, form) },
		design.EntriesOpts[studio.Step]{Add: kit.Msg("web.studio.steps.add"), Min: 1, Move: true, Place: beforeShown})
}

// beforeShown is where a new step goes: before the one that draws the result, because after it there is
// nothing left to work with.
func beforeShown(steps []studio.Step) int {
	last := len(steps) - 1
	if last >= 0 && isKind(studio.Show)(steps[last]) {
		return last
	}
	return len(steps)
}

// freeStep is an id that no step has.
func freeStep(steps []studio.Step) string {
	for n := len(steps) + 1; ; n++ {
		id := "n" + strconv.Itoa(n)
		if !slices.ContainsFunc(steps, func(s studio.Step) bool { return s.ID == id }) {
			return id
		}
	}
}

// filled gives a step what its kind cannot do without.
func filled(s studio.Step) studio.Step {
	switch {
	case s.Kind == studio.Keep && s.Test == "":
		s.Test = studio.Is
	case s.Kind == studio.AddUp && s.Sum == "":
		s.Sum = studio.Added
	case s.Kind == studio.Show && s.List.Rows == 0:
		s.List.Rows = 5
	case s.Kind == studio.Button && s.Press == "":
		s.Press = studio.ApplyRules
	case s.Kind == studio.Take && s.Of == "" && s.Formula == "" && s.Chart.Over == "":
		s.Of = studio.Transactions
	}
	return s
}

// stepFields are the settings of one step: what it does, what for, and what comes out.
func (p *page) stepFields(ctx context.Context, model stepModel, tile tileModel, form studio.Form) []stepField {
	id := model.Peek().ID
	result := stepField{Field: widgets.Field{Name: "result", Label: kit.Msg("web.studio.step.result"), Span: -1, Render: func(ctx context.Context, _ widgets.FieldBinding) h.Node {
		return p.stepResult(ctx, id)
	}}}
	if model.Peek().Kind == studio.Former {
		return []stepField{{Field: widgets.Field{Name: "former", Label: kit.Msg("web.studio.step.former"), Span: -1, Render: func(ctx context.Context, _ widgets.FieldBinding) h.Node {
			return h.P(ds.Muted, kit.Msg("web.studio.step.old").Node(ctx))
		}}}, result}
	}
	when := func(fits func(studio.Step) bool) hides {
		return func(t *rx.Track, _ func(string) string) bool { return !fits(model.Value(t)) }
	}
	fields := []stepField{
		design.ChosenInput(model, widgets.Field{Name: "kind", Span: -1,
			Label: kit.Fn(func(t *rx.Track) string {
				return i18n.T(ctx, "web.studio.step", i18n.Int("number", place(tile.Value(t).Steps, id)+1))
			}),
			Help: kit.Fn(func(t *rx.Track) string {
				return i18n.T(ctx, "web.studio.step."+string(model.Value(t).Kind)+".help")
			}),
		}, func(s studio.Step) string { return string(s.Kind) }, func(s *studio.Step, v string) { s.Kind = studio.StepKind(v); *s = filled(*s) },
			design.WordOptions("web.studio.step.", everyStep...)),
	}
	fields = append(fields, takeFields(model, form, when)...)
	fields = append(fields, p.sourceFields(model, tile, when)...)
	fields = append(fields, p.columnFields(model, tile, when)...)
	fields = append(fields, showFields(model, form, when)...)
	fields = append(fields, buttonFields(model, when)...)
	return append(fields, nameField(model, when), result)
}

// place is where a step stands.
func place(steps []studio.Step, id string) int {
	return slices.IndexFunc(steps, func(s studio.Step) bool { return s.ID == id })
}

// stepResult says what comes out of a step, or why nothing does.
func (p *page) stepResult(ctx context.Context, id string) h.Node {
	return h.P(ds.Muted, h.Text(func(t *rx.Track) string {
		for _, step := range p.worked.Get(t) {
			if step.ID == id {
				return resultText(ctx, step)
			}
		}
		return ""
	}))
}

func resultText(ctx context.Context, step studio.StepShown) string {
	switch {
	case step.Problem != nil:
		return problemText(ctx, step.Problem)
	case step.Waits != "":
		return i18n.T(ctx, "web.studio.step.waits."+string(step.Waits))
	case step.Value != nil:
		return i18n.T(ctx, "web.studio.step.value", i18n.Str("value", valueText(ctx, *step.Value)))
	case step.Rows >= 0 && step.Grouped:
		return i18n.Plural(ctx, "web.studio.step.groups", float64(step.Rows))
	case step.Rows >= 0:
		return i18n.Plural(ctx, "web.studio.step.rows", float64(step.Rows))
	}
	return ""
}

// tried is what a tile would show as it is in the form, with what came out of its steps.
func (p *page) tried(ctx context.Context, draft studio.Draft) (studio.Shown, error) {
	shown, err := p.Made.Preview(ctx, draft, studio.View{})
	if err == nil {
		p.worked.Set(shown.Steps)
	}
	return shown, err
}

// countedInSteps explains the records, charts and figures that the steps of a tile start with.
func (p *page) countedInSteps(ctx context.Context, steps []studio.Step) ([]counted, error) {
	var out []counted
	for _, step := range steps {
		part := studio.Draft{Kind: studio.Figure, Lines: []studio.Line{{Formula: step.Formula}}}
		switch {
		case step.Kind != studio.Take && step.Kind != studio.Work && step.Kind != studio.Choose:
			continue
		case step.Of != "":
			part = studio.Draft{Kind: studio.Records, List: step.List}
			part.List.Of = step.Of
		case step.Chart.Over != "":
			part = studio.Draft{Kind: studio.Chart, Chart: step.Chart}
		}
		found, err := p.countedIn(ctx, part)
		if err != nil {
			return nil, err
		}
		for _, one := range found {
			if !slices.ContainsFunc(out, func(c counted) bool { return c.id == one.id }) {
				out = append(out, one)
			}
		}
	}
	return out, nil
}
