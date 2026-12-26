// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

type (
	tileModel = *validate.TypedForm[studio.Draft]
	tileField = widgets.FormField[studio.Draft]
)

// tileFields are the settings of a tile: its title, those of its kind, then when and where.
func (p *page) tileFields(ctx context.Context, model tileModel, form studio.Form) []tileField {
	fields := []tileField{
		design.TextInput(model, widgets.Field{Name: "title", Label: kit.Msg("web.studio.field.title"), Required: true, MaxLength: 60},
			func(d studio.Draft) string { return d.Title }, func(d *studio.Draft, v string) { d.Title = v }),
	}
	draft := model.Peek()
	var rare []tileField
	switch draft.Kind {
	case studio.Figure:
		line, more := lineFields(model, form)
		fields, rare = append(append(fields, line...), moreLines(model, form)), more
	case studio.Records:
		fields = append(fields, listFields(model, form)...)
	case studio.Chart:
		fields = append(fields, chartFields(model, form)...)
	case studio.Note:
		fields = append(fields, design.TextInput(model, widgets.Field{Name: "text", Label: kit.Msg("web.studio.field.text"), Help: kit.Msg("web.studio.field.text.help"), Kind: widgets.FieldTextarea, Required: true},
			func(d studio.Draft) string { return d.Text }, func(d *studio.Draft, v string) { d.Text = v }))
	case studio.Picture, studio.Table:
		fields = append(fields, fileFields(model, form)...)
	case studio.Steps:
		fields = append(fields, p.stepsInput(ctx, model, form))
	}
	if draft.Kind != studio.Note && draft.Kind != studio.Picture && draft.Kind != studio.Table {
		rare = append(rare, alwaysChoiceInput(model, widgets.Field{Name: "time", Label: kit.Msg("web.studio.field.time"), Hidden: unless(model, hasTime)},
			func(d studio.Draft) string { return string(d.Time) }, func(d *studio.Draft, v string) { d.Time = studio.Time(v) },
			options("web.studio.time.", studio.OnPage, studio.ThisMonth, studio.LastMonth, studio.ThisYear, studio.AnyTime)))
	}
	var places []kit.Option
	for _, place := range form.Places {
		places = append(places, kit.Option{Value: place.ID, Label: kit.Lit(placeName(ctx, place))})
	}
	fields = append(fields,
		design.ListInput(model, widgets.Field{Name: "places", Label: kit.Msg("web.studio.field.on")},
			func(d studio.Draft) []string { return d.Places }, func(d *studio.Draft, v []string) { d.Places = v }, places))
	rare = append(rare,
		design.ChoiceInput(model, widgets.Field{Name: "width", Label: kit.Msg("web.studio.field.width")},
			func(d studio.Draft) string { return strconv.Itoa(int(d.Width)) },
			func(d *studio.Draft, v string) { width, _ := strconv.Atoi(v); d.Width = studio.Width(width) }, widths(draft)))
	return append(fields, design.FoldOpen(kit.Msg("web.studio.field.more"), false, rare...)...)
}

// hasTime reports that the time makes a difference. Accounts, budgets and the like are always those of
// now, and a chart over months has months of its own.
func hasTime(draft studio.Draft) bool {
	switch draft.Kind {
	case studio.Records:
		return draft.List.Of == studio.Transactions || draft.List.Of == studio.Categories
	case studio.Chart:
		return draft.Chart.Over == studio.Shares
	}
	return true
}

// widths are those that suit the tile. Only a single figure can be small.
func widths(draft studio.Draft) []kit.Option {
	out := []kit.Option{{Value: "2", Label: kit.Msg("web.studio.width.half")}, {Value: "4", Label: kit.Msg("web.studio.width.full")}}
	if draft.Kind == studio.Figure && len(draft.Lines) == 1 {
		out = append([]kit.Option{{Value: "1", Label: kit.Msg("web.studio.width.small")}}, out...)
	}
	return out
}

// options are choices whose labels are in the copy under a common beginning.
// alwaysChoiceInput renders radios for up to four options and a dropdown with no empty placeholder
// for five or more.
func alwaysChoiceInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) string, set func(*T, string), opts []kit.Option) widgets.FormField[T] {
	if len(opts) <= 4 {
		return design.ChoiceInput(model, field, get, set, opts)
	}
	field.Kind, field.Options = widgets.FieldSelect, opts
	return design.TextInput(model, field, get, set)
}

func options[V ~string](prefix string, values ...V) []kit.Option {
	out := make([]kit.Option, len(values))
	for i, value := range values {
		out[i] = kit.Option{Value: string(value), Label: kit.Msg(prefix + string(value))}
	}
	return out
}

// choices are records to pick from, after the words for all of them. One that was chosen and has
// been deleted since stays in the list, so that the form does not look as if nothing was chosen.
func choices(all, chosen string, records []studio.Choice) []kit.Option {
	out := []kit.Option{{Label: kit.Msg(all)}}
	if chosen != "" && !slices.ContainsFunc(records, func(c studio.Choice) bool { return c.ID == chosen }) {
		out = append(out, kit.Option{Value: chosen, Label: kit.Msg("web.studio.any.deleted")})
	}
	for _, record := range records {
		out = append(out, kit.Option{Value: record.ID, Label: kit.Lit(record.Name)})
	}
	return out
}

func words(all string, texts []string) []kit.Option {
	out := []kit.Option{{Label: kit.Msg(all)}}
	for _, text := range texts {
		out = append(out, kit.Option{Value: text, Label: kit.Lit(text)})
	}
	return out
}

// figureInput asks for a figure by its name, or for a formula that is typed.
func figureInput[T any](model *validate.TypedForm[T], field widgets.Field, form studio.Form, get func(T) string, set func(*T, string)) widgets.FormField[T] {
	return design.PickInput(model, field, get, set, func(ctx context.Context, _ T) ([]kit.Option, error) {
		out := make([]kit.Option, len(form.Figures))
		for i, figure := range form.Figures {
			out[i] = kit.Option{Value: figure.ID, Label: kit.Lit(labelText(ctx, figure.Label))}
		}
		return out, nil
	}, design.Free)
}

// lineFields are the settings of the first figure of a tile, and those few people need. Changing one
// leaves the draft of before as it was, because the form compares the two.
func lineFields(model tileModel, form studio.Form) (fields, rare []tileField) {
	line := func(d studio.Draft) studio.Line { return d.Lines[0] }
	change := func(d *studio.Draft, do func(*studio.Line)) {
		d.Lines = slices.Clone(d.Lines)
		do(&d.Lines[0])
	}
	fields = []tileField{
		figureInput(model, widgets.Field{Name: "lines.0.formula", Label: kit.Msg("web.studio.field.figure"), Help: kit.Msg("web.studio.field.figure.help"), Required: true}, form,
			func(d studio.Draft) string { return line(d).Formula },
			func(d *studio.Draft, v string) { change(d, func(l *studio.Line) { l.Formula = v }) }),
		design.TextInput(model, widgets.Field{Name: "lines.0.below", Label: kit.Msg("web.studio.field.line"), Help: kit.Msg("web.studio.field.line.help")},
			func(d studio.Draft) string { return line(d).Below },
			func(d *studio.Draft, v string) { change(d, func(l *studio.Line) { l.Below = v }) }),
	}
	return fields, []tileField{
		figureInput(model, widgets.Field{Name: "lines.0.target", Label: kit.Msg("web.studio.field.target"), Help: kit.Msg("web.studio.field.target.help")}, form,
			func(d studio.Draft) string { return line(d).Target },
			func(d *studio.Draft, v string) { change(d, func(l *studio.Line) { l.Target = v }) }),
		design.ChoiceInput(model, widgets.Field{Name: "lines.0.shown", Label: kit.Msg("web.studio.figure.shown"), Help: kit.Msg("web.studio.figure.shown.help")},
			func(d studio.Draft) string { return string(line(d).Shown) },
			func(d *studio.Draft, v string) { change(d, func(l *studio.Line) { l.Shown = studio.ValueKind(v) }) }, shownAs()),
		design.SwitchInput(model, widgets.Field{Name: "lines.0.compare", Label: kit.Msg("web.studio.field.compare")},
			func(d studio.Draft) bool { return line(d).Compare },
			func(d *studio.Draft, v bool) { change(d, func(l *studio.Line) { l.Compare = v }) }),
	}
}

// mostLines is how many figures one tile takes.
const mostLines = 4

// moreLines are the figures below the first one. A tile with several is no longer a small one.
func moreLines(model tileModel, form studio.Form) tileField {
	return design.EntriesInput(model, widgets.Field{Name: "lines", Label: kit.Msg("web.studio.field.lines")},
		func(d studio.Draft) []studio.Line { return d.Lines[1:] },
		func(d *studio.Draft, more []studio.Line) {
			d.Lines = append(slices.Clone(d.Lines[:1]), more...)
			if len(more) > 0 && d.Width == studio.Small {
				d.Width = studio.Half
			}
		},
		func() studio.Line { return studio.Line{Shown: studio.Number} },
		func(one *validate.TypedForm[studio.Line]) []widgets.FormField[studio.Line] {
			return []widgets.FormField[studio.Line]{
				figureInput(one, widgets.Field{Name: "formula", Label: kit.Msg("web.studio.field.figure"), Required: true}, form,
					func(l studio.Line) string { return l.Formula }, func(l *studio.Line, v string) { l.Formula = v }),
				design.TextInput(one, widgets.Field{Name: "below", Label: kit.Msg("web.studio.field.line")},
					func(l studio.Line) string { return l.Below }, func(l *studio.Line, v string) { l.Below = v }),
			}
		}, design.EntriesOpts[studio.Line]{Add: kit.Msg("web.studio.field.lines.add"), Max: mostLines - 1})
}

// unless hides a field that means nothing for what is chosen.
func unless(model tileModel, useful func(studio.Draft) bool) func(*rx.Track, func(string) string) bool {
	return func(t *rx.Track, _ func(string) string) bool { return !useful(model.Value(t)) }
}

func listFields(model tileModel, form studio.Form) []tileField {
	list := func(d *studio.Draft) *studio.List { return &d.List }
	fields := []tileField{alwaysChoiceInput(model, widgets.Field{Name: "list.of", Label: kit.Msg("web.studio.field.records")},
		func(d studio.Draft) string { return string(d.List.Of) }, func(d *studio.Draft, v string) { d.List.Of = studio.Listed(v) },
		options("web.studio.records.", everyRecord...))}
	fields = append(fields, narrowing(model, "list.", form, func(d studio.Draft) studio.Listed { return d.List.Of }, list)...)
	return append(fields, sorting(model, "list.", nil, list)...)
}

func chartFields(model tileModel, form studio.Form) []tileField {
	return charting(model, "chart.", form, func(studio.Draft) bool { return true }, func(d *studio.Draft) *studio.ChartOf { return &d.Chart })
}

func fileFields(model tileModel, form studio.Form) []tileField {
	picture := model.Peek().Kind == studio.Picture
	var files []kit.Option
	for _, file := range form.Files {
		if file.Picture == picture {
			files = append(files, kit.Option{Value: file.ID, Label: kit.Lit(file.Name)})
		}
	}
	fields := []tileField{design.ChoiceInput(model, widgets.Field{Name: "file", Label: kit.Msg("web.studio.field.file"), Required: true},
		func(d studio.Draft) string { return d.File.ID }, func(d *studio.Draft, v string) { d.File.ID = v }, files)}
	if picture {
		fields = append(fields, design.TextInput(model, widgets.Field{Name: "describe", Label: kit.Msg("web.studio.field.describe"), Required: true},
			func(d studio.Draft) string { return d.File.Describe }, func(d *studio.Draft, v string) { d.File.Describe = v }))
	}
	return fields
}
