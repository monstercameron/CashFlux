// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// whenStep hides a field that means nothing for a step.
type whenStep func(fits func(studio.Step) bool) hides

func isKind(kinds ...studio.StepKind) func(studio.Step) bool {
	return func(s studio.Step) bool { return slices.Contains(kinds, s.Kind) }
}

// startsWith is what a step takes: records, a figure or a chart.
func startsWith(s studio.Step) string {
	switch {
	case s.Kind != studio.Take:
		return ""
	case s.Of != "":
		return string(s.Of)
	case s.Chart.Over != "":
		return fromChart
	}
	return fromFigure
}

// valueRead reads a reactive string without depending on StringFieldAdapter's WatchSync.
type valueRead struct {
	get  rx.Getter[string]
	peek func() string
}

func (r valueRead) Get(t *rx.Track) string { return r.get(t) }
func (r valueRead) Peek() string           { return r.peek() }

// liveChoice keeps a step choice's displayed value synced with model.Value even when EntriesInput
// creates the row form without a reactive owner (so StringFieldAdapter's own WatchSync never runs).
func liveChoice(field stepField, model stepModel, get func(studio.Step) string) stepField {
	field.Binding.Value = valueRead{
		get:  func(t *rx.Track) string { return get(model.Value(t)) },
		peek: func() string { return get(model.Peek()) },
	}
	return field
}

// takeFields say what a step starts with, and the formula of one that works something out.
func takeFields(model stepModel, form studio.Form, when whenStep) []stepField {
	take := func(s *studio.Step, v string) {
		s.Of, s.Formula, s.Chart = "", "", studio.ChartOf{}
		switch v {
		case fromFigure:
		case fromChart:
			s.Chart = studio.ChartOf{Over: studio.Spending, Months: 12}
		default:
			s.Of = studio.Listed(v)
		}
	}
	fields := []stepField{
		liveChoice(design.ChosenInput(model, widgets.Field{Name: "of", Label: kit.Msg("web.studio.step.of"), Hidden: when(isKind(studio.Take))}, startsWith, take,
			append(design.WordOptions("web.studio.records.", everyRecord...),
				kit.Option{Value: fromFigure, Label: kit.Msg("web.studio.step.of.figure")}, kit.Option{Value: fromChart, Label: kit.Msg("web.studio.step.of.chart")})), model, startsWith),
		figureInput(model, widgets.Field{Name: "formula", Label: kit.Msg("web.studio.step.formula"), Help: kit.Msg("web.studio.step.formula.help"), Required: true,
			Hidden: when(func(s studio.Step) bool {
				return s.Kind == studio.Work || s.Kind == studio.Choose || startsWith(s) == fromFigure
			})}, form, func(s studio.Step) string { return s.Formula }, func(s *studio.Step, v string) { s.Formula = v }),
	}
	fields = append(fields, narrowing(model, "list.", form, func(s studio.Step) studio.Listed {
		if s.Kind != studio.Take {
			return ""
		}
		return s.Of
	}, func(s *studio.Step) *studio.List { return &s.List })...)
	return append(fields, charting(model, "chart.", form, func(s studio.Step) bool { return startsWith(s) == fromChart }, func(s *studio.Step) *studio.ChartOf { return &s.Chart })...)
}

// mostJoined is how many results can stand below one another.
const mostJoined = 4

// sourceFields say which steps a step takes from. Most take from the one above, and nobody has to say so.
func (p *page) sourceFields(model stepModel, tile tileModel, when whenStep) []stepField {
	id := model.Peek().ID
	from := func(n int, field widgets.Field, fits func(studio.Step) bool) stepField {
		field.Hidden = when(fits)
		return p.redrawn(tile, id, design.PickInput(model, field,
			func(s studio.Step) string {
				if n < len(s.From) {
					return s.From[n]
				}
				return ""
			},
			func(s *studio.Step, v string) {
				all := slices.Clone(s.From)
				for len(all) <= n {
					all = append(all, "")
				}
				all[n] = v
				for len(all) > 0 && all[len(all)-1] == "" {
					all = all[:len(all)-1]
				}
				s.From = all
			},
			func(ctx context.Context, _ studio.Step) ([]kit.Option, error) {
				return stepsBefore(ctx, tile.Peek().Steps, id), nil
			}))
	}
	// With two steps there is only the one above.
	narrow := func(s studio.Step) bool {
		return isKind(studio.Keep, studio.AddUp, studio.Show)(s) && (len(s.From) > 0 || place(tile.Peek().Steps, id) > 1)
	}
	fields := []stepField{
		from(0, widgets.Field{Name: "from", Label: kit.Msg("web.studio.step.from"), Placeholder: kit.Msg("web.studio.step.above")}, narrow),
		from(0, widgets.Field{Name: "from.yes", Label: kit.Msg("web.studio.step.from.yes")}, isKind(studio.Choose)),
		from(1, widgets.Field{Name: "from.no", Label: kit.Msg("web.studio.step.from.no")}, isKind(studio.Choose)),
	}
	for n := range mostJoined {
		fields = append(fields, from(n, widgets.Field{Name: "part." + strconv.Itoa(n), Label: kit.Msg("web.studio.step.from.part", i18n.Int("number", n+1))}, isKind(studio.Join)))
	}
	return fields
}

// stepsBefore are the steps above this one, by their number and what they do.
func stepsBefore(ctx context.Context, steps []studio.Step, id string) []kit.Option {
	var out []kit.Option
	for i, step := range steps {
		if step.ID == id {
			break
		}
		does := i18n.T(ctx, "web.studio.step."+string(step.Kind))
		if step.Name != "" {
			does = step.Name
		}
		out = append(out, kit.Option{Value: step.ID, Label: kit.Lit(i18n.T(ctx, "web.studio.step.at", i18n.Int("number", i+1), i18n.Str("does", does)))})
	}
	return out
}

// columnFields say which column a step keeps rows by or adds up.
func (p *page) columnFields(model stepModel, tile tileModel, when whenStep) []stepField {
	id := model.Peek().ID
	columns := func(ctx context.Context, _ studio.Step) ([]kit.Option, error) {
		return p.columns(ctx, tile.Peek().Steps, id), nil
	}
	summed := func(s studio.Step) bool { return s.Kind == studio.AddUp && s.Sum != studio.Rows }
	return []stepField{
		liveChoice(design.ChosenInput(model, widgets.Field{Name: "sum", Label: kit.Msg("web.studio.step.how"), Hidden: when(isKind(studio.AddUp))},
			func(s studio.Step) string { return string(s.Sum) }, func(s *studio.Step, v string) { s.Sum = studio.Sum(v) },
			design.WordOptions("web.studio.step.sum.", studio.Added, studio.Rows, studio.Average, studio.Smallest, studio.Greatest)), model,
			func(s studio.Step) string { return string(s.Sum) }),
		p.redrawn(tile, id, design.PickInput(model, widgets.Field{Name: "column", Label: kit.Msg("web.studio.step.column"), Required: true,
			Hidden: when(func(s studio.Step) bool { return s.Kind == studio.Keep || summed(s) })},
			func(s studio.Step) string { return s.Column }, func(s *studio.Step, v string) { s.Column = v }, columns)),
		p.redrawn(tile, id, design.PickInput(model, widgets.Field{Name: "by", Label: kit.Msg("web.studio.step.by"), Placeholder: kit.Msg("web.studio.step.by.none"), Hidden: when(isKind(studio.AddUp))},
			func(s studio.Step) string { return s.By }, func(s *studio.Step, v string) { s.By = v }, columns)),
		liveChoice(design.ChosenInput(model, widgets.Field{Name: "test", Label: kit.Msg("web.studio.step.test"), Hidden: when(isKind(studio.Keep))},
			func(s studio.Step) string { return string(s.Test) }, func(s *studio.Step, v string) { s.Test = studio.Test(v) },
			design.WordOptions("web.studio.step.test.", studio.Is, studio.IsNot, studio.Contains, studio.More, studio.Less)), model,
			func(s studio.Step) string { return string(s.Test) }),
		design.TextInput(model, widgets.Field{Name: "value", Label: kit.Msg("web.studio.step.with"), Hidden: when(isKind(studio.Keep))},
			func(s studio.Step) string { return s.Value }, func(s *studio.Step, v string) { s.Value = v }),
	}
}

// columns are those of the rows that a step gets.
func (p *page) columns(ctx context.Context, steps []studio.Step, id string) []kit.Option {
	at := place(steps, id)
	if at < 0 {
		return nil
	}
	source := ""
	if len(steps[at].From) > 0 {
		source = steps[at].From[0]
	} else if at > 0 {
		source = steps[at-1].ID
	}
	var out []kit.Option
	for _, step := range p.worked.Peek() {
		if step.ID != source {
			continue
		}
		for _, column := range step.Columns {
			out = append(out, kit.Option{Value: column.Name, Label: kit.Lit(labelText(ctx, column.Label))})
		}
	}
	return out
}

// redrawn draws a field anew when what it can choose from is another list: the steps above it, or the
// columns they give.
func (p *page) redrawn(tile tileModel, id string, field stepField) stepField {
	draw := field.Render
	field.Render = func(ctx context.Context, b widgets.FieldBinding) h.Node {
		return h.Key(func(t *rx.Track) string {
			p.worked.Get(t)
			steps := tile.Value(t).Steps
			var all strings.Builder
			for _, option := range append(stepsBefore(ctx, steps, id), p.columns(ctx, steps, id)...) {
				all.WriteString(option.Value + "=" + option.Label.Resolve(ctx) + "\n")
			}
			return all.String()
		}, func(ctx context.Context, _ string) h.Node { return draw(ctx, b) })
	}
	return field
}

// showFields say how a result is drawn.
func showFields(model stepModel, form studio.Form, when whenStep) []stepField {
	shows := func(as ...studio.Kind) func(studio.Step) bool {
		return func(s studio.Step) bool { return s.Kind == studio.Show && slices.Contains(as, s.As) }
	}
	line := func(name, label string, read func(studio.Line) string, write func(*studio.Line, string)) stepField {
		get, set := partOf(func(s *studio.Step) *studio.Line { return &s.Line }, read, write)
		return design.TextInput(model, widgets.Field{Name: name, Label: kit.Msg(label), Help: kit.Msg(label + ".help"), Hidden: when(shows(studio.Figure))}, get, set)
	}
	target, setTarget := partOf(func(s *studio.Step) *studio.Line { return &s.Line }, func(l studio.Line) string { return l.Target }, func(l *studio.Line, v string) { l.Target = v })
	fields := []stepField{
		design.ChoiceInput(model, widgets.Field{Name: "as", Label: kit.Msg("web.studio.step.as"), Hidden: when(isKind(studio.Show))},
			func(s studio.Step) string { return string(s.As) }, func(s *studio.Step, v string) { s.As = studio.Kind(v) },
			append([]kit.Option{{Label: kit.Msg("web.studio.step.as.fits")}}, design.WordOptions("web.studio.kind.", studio.Figure, studio.Records, studio.Chart)...)),
		line("below", "web.studio.field.line", func(l studio.Line) string { return l.Below }, func(l *studio.Line, v string) { l.Below = v }),
		figureInput(model, widgets.Field{Name: "target", Label: kit.Msg("web.studio.field.target"), Hidden: when(shows(studio.Figure))}, form, target, setTarget),
	}
	sorted := sorting(model, "list.", when(shows("", studio.Records)), func(s *studio.Step) *studio.List { return &s.List })
	sorted[0] = liveChoice(sorted[0], model, func(s studio.Step) string { return string(s.List.Order) })
	sorted[1] = liveChoice(sorted[1], model, func(s studio.Step) string { return strconv.Itoa(s.List.Rows) })
	fields = append(fields, sorted...)
	return append(fields, design.TextInput(model, widgets.Field{Name: "heading", Label: kit.Msg("web.studio.step.heading"), Help: kit.Msg("web.studio.step.heading.help"), Hidden: when(isKind(studio.Show))},
		func(s studio.Step) string { return s.Value }, func(s *studio.Step, v string) { s.Value = v }))
}

// buttonFields say what a button does and what stands on it.
func buttonFields(model stepModel, when whenStep) []stepField {
	return []stepField{liveChoice(design.ChoiceInput(model, widgets.Field{Name: "press", Label: kit.Msg("web.studio.step.press"), Hidden: when(isKind(studio.Button))},
		func(s studio.Step) string { return string(s.Press) }, func(s *studio.Step, v string) { s.Press = studio.Pressed(v) },
		design.WordOptions("web.studio.press.", studio.ApplyRules, studio.BookDue, studio.AddTask)), model,
		func(s studio.Step) string { return string(s.Press) }),
		design.TextInput(model, widgets.Field{Name: "words", Label: kit.Msg("web.studio.step.words"), Help: kit.Msg("web.studio.step.words.help"), Hidden: when(isKind(studio.Button))},
			func(s studio.Step) string { return s.Value }, func(s *studio.Step, v string) { s.Value = v }),
	}
}

// nameField lets the formulas of later steps use the value of this one.
func nameField(model stepModel, when whenStep) stepField {
	return design.TextInput(model, widgets.Field{Name: "name", Label: kit.Msg("web.studio.step.name"), Help: kit.Msg("web.studio.step.name.help"),
		Hidden: when(func(s studio.Step) bool { return isKind(studio.Work, studio.AddUp)(s) || startsWith(s) == fromFigure })},
		func(s studio.Step) string { return s.Name }, func(s *studio.Step, v string) { s.Name = v })
}
