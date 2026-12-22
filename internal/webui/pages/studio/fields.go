// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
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
func tileFields(ctx context.Context, model tileModel, form studio.Form) []tileField {
	fields := []tileField{
		design.TextInput(model, widgets.Field{Name: "title", Label: kit.Msg("web.studio.field.title"), Required: true, MaxLength: 60},
			func(d studio.Draft) string { return d.Title }, func(d *studio.Draft, v string) { d.Title = v }),
	}
	draft := model.Peek()
	switch draft.Kind {
	case studio.Figure:
		for i := range draft.Lines {
			fields = append(fields, lineFields(ctx, model, form, i, len(draft.Lines) > 1)...)
		}
	case studio.Records:
		fields = append(fields, listFields(model, form)...)
	case studio.Chart:
		fields = append(fields, chartFields(ctx, model, form)...)
	case studio.Note:
		fields = append(fields, design.TextInput(model, widgets.Field{Name: "text", Label: kit.Msg("web.studio.field.text"), Help: kit.Msg("web.studio.field.text.help"), Kind: widgets.FieldTextarea, Required: true},
			func(d studio.Draft) string { return d.Text }, func(d *studio.Draft, v string) { d.Text = v }))
	case studio.Picture, studio.Table:
		fields = append(fields, fileFields(model, form)...)
	}
	if draft.Kind != studio.Note && draft.Kind != studio.Picture && draft.Kind != studio.Table {
		fields = append(fields, design.ChoiceInput(model, widgets.Field{Name: "time", Label: kit.Msg("web.studio.field.time")},
			func(d studio.Draft) string { return string(d.Time) }, func(d *studio.Draft, v string) { d.Time = studio.Time(v) },
			options("web.studio.time.", studio.OnPage, studio.ThisMonth, studio.LastMonth, studio.ThisYear)))
	}
	var places []kit.Option
	for _, place := range form.Places {
		places = append(places, kit.Option{Value: place.ID, Label: kit.Lit(placeName(ctx, place))})
	}
	return append(fields,
		design.ListInput(model, widgets.Field{Name: "places", Label: kit.Msg("web.studio.field.on")},
			func(d studio.Draft) []string { return d.Places }, func(d *studio.Draft, v []string) { d.Places = v }, places),
		design.ChoiceInput(model, widgets.Field{Name: "width", Label: kit.Msg("web.studio.field.width")},
			func(d studio.Draft) string { return strconv.Itoa(int(d.Width)) },
			func(d *studio.Draft, v string) { width, _ := strconv.Atoi(v); d.Width = studio.Width(width) }, widths(draft)))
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
func figureInput(model tileModel, field widgets.Field, form studio.Form, get func(studio.Draft) string, set func(*studio.Draft, string)) tileField {
	return design.PickInput(model, field, get, set, func(ctx context.Context, _ studio.Draft) ([]kit.Option, error) {
		out := make([]kit.Option, len(form.Figures))
		for i, figure := range form.Figures {
			out[i] = kit.Option{Value: figure.ID, Label: kit.Lit(labelText(ctx, figure.Label))}
		}
		return out, nil
	}, design.Free)
}

// lineFields are the settings of one figure of the tile. Changing one leaves the draft of before as
// it was, because the form compares the two.
func lineFields(_ context.Context, model tileModel, form studio.Form, i int, numbered bool) []tileField {
	line := func(d studio.Draft) studio.Line { return d.Lines[i] }
	change := func(d *studio.Draft, do func(*studio.Line)) {
		d.Lines = slices.Clone(d.Lines)
		do(&d.Lines[i])
	}
	name := func(part string) string { return "lines." + strconv.Itoa(i) + "." + part }
	label := kit.Msg("web.studio.field.figure")
	if numbered {
		label = kit.Msg("web.studio.field.figure.n", i18n.Int("number", i+1))
	}
	fields := []tileField{
		figureInput(model, widgets.Field{Name: name("formula"), Label: label, Help: kit.Msg("web.studio.field.figure.help"), Required: true}, form,
			func(d studio.Draft) string { return line(d).Formula },
			func(d *studio.Draft, v string) { change(d, func(l *studio.Line) { l.Formula = v }) }),
		design.TextInput(model, widgets.Field{Name: name("below"), Label: kit.Msg("web.studio.field.line"), Help: kit.Msg("web.studio.field.line.help")},
			func(d studio.Draft) string { return line(d).Below },
			func(d *studio.Draft, v string) { change(d, func(l *studio.Line) { l.Below = v }) }),
	}
	return append(fields, design.Fold(kit.Msg("web.studio.field.more"),
		figureInput(model, widgets.Field{Name: name("target"), Label: kit.Msg("web.studio.field.target"), Help: kit.Msg("web.studio.field.target.help")}, form,
			func(d studio.Draft) string { return line(d).Target },
			func(d *studio.Draft, v string) { change(d, func(l *studio.Line) { l.Target = v }) }),
		design.ChoiceInput(model, widgets.Field{Name: name("shown"), Label: kit.Msg("web.studio.figure.shown"), Help: kit.Msg("web.studio.figure.shown.help")},
			func(d studio.Draft) string { return string(line(d).Shown) },
			func(d *studio.Draft, v string) { change(d, func(l *studio.Line) { l.Shown = studio.ValueKind(v) }) }, shownAs()),
		design.SwitchInput(model, widgets.Field{Name: name("compare"), Label: kit.Msg("web.studio.field.compare")},
			func(d studio.Draft) bool { return line(d).Compare },
			func(d *studio.Draft, v bool) { change(d, func(l *studio.Line) { l.Compare = v }) }),
	)...)
}

// unless hides a field that means nothing for what is chosen.
func unless(model tileModel, useful func(studio.Draft) bool) func(*rx.Track, func(string) string) bool {
	return func(t *rx.Track, _ func(string) string) bool { return !useful(model.Value(t)) }
}

func listFields(model tileModel, form studio.Form) []tileField {
	of := func(kinds ...studio.Listed) func(*rx.Track, func(string) string) bool {
		return unless(model, func(d studio.Draft) bool { return slices.Contains(kinds, d.List.Of) })
	}
	return []tileField{
		design.ChoiceInput(model, widgets.Field{Name: "list.of", Label: kit.Msg("web.studio.field.records")},
			func(d studio.Draft) string { return string(d.List.Of) }, func(d *studio.Draft, v string) { d.List.Of = studio.Listed(v) },
			options("web.studio.records.", studio.Transactions, studio.Accounts, studio.Budgets, studio.Goals, studio.Bills, studio.Tasks, studio.Categories)),
		design.ChoiceInput(model, widgets.Field{Name: "list.accountId", Label: kit.Msg("web.studio.field.account"), Hidden: of(studio.Transactions, studio.Bills), Kind: widgets.FieldSelect},
			func(d studio.Draft) string { return d.List.AccountID }, func(d *studio.Draft, v string) { d.List.AccountID = v }, choices("web.studio.any.account", model.Peek().List.AccountID, form.Accounts)),
		design.ChoiceInput(model, widgets.Field{Name: "list.categoryId", Label: kit.Msg("web.studio.field.category"), Hidden: of(studio.Transactions, studio.Budgets)},
			func(d studio.Draft) string { return d.List.CategoryID }, func(d *studio.Draft, v string) { d.List.CategoryID = v }, choices("web.studio.any.category", model.Peek().List.CategoryID, form.Categories)),
		design.ChoiceInput(model, widgets.Field{Name: "list.tag", Label: kit.Msg("web.studio.field.tag"), Hidden: of(studio.Transactions)},
			func(d studio.Draft) string { return d.List.Tag }, func(d *studio.Draft, v string) { d.List.Tag = v }, words("web.studio.any.tag", form.Tags)),
		design.ChoiceInput(model, widgets.Field{Name: "list.memberId", Label: kit.Msg("web.studio.field.member")},
			func(d studio.Draft) string { return d.List.MemberID }, func(d *studio.Draft, v string) { d.List.MemberID = v }, choices("web.studio.any.member", model.Peek().List.MemberID, form.Members)),
		design.ChoiceInput(model, widgets.Field{Name: "list.rows", Label: kit.Msg("web.studio.field.rows")},
			func(d studio.Draft) string { return strconv.Itoa(d.List.Rows) }, func(d *studio.Draft, v string) { d.List.Rows, _ = strconv.Atoi(v) }, numbers("web.studio.rows", 3, 5, 10)),
	}
}

func numbers(label string, counts ...int) []kit.Option {
	out := make([]kit.Option, len(counts))
	for i, count := range counts {
		out[i] = kit.Option{Value: strconv.Itoa(count), Label: kit.Msg(label, i18n.Int("count", count))}
	}
	return out
}

func chartFields(_ context.Context, model tileModel, form studio.Form) []tileField {
	over := func(kinds ...studio.ChartKind) func(*rx.Track, func(string) string) bool {
		return unless(model, func(d studio.Draft) bool { return slices.Contains(kinds, d.Chart.Over) })
	}
	return []tileField{
		design.ChoiceInput(model, widgets.Field{Name: "chart.over", Label: kit.Msg("web.studio.field.over")},
			func(d studio.Draft) string { return string(d.Chart.Over) }, func(d *studio.Draft, v string) { d.Chart.Over = studio.ChartKind(v) },
			options("web.studio.over.", studio.NetWorth, studio.Flow, studio.Spending, studio.Shares, studio.OfFigure)),
		figureInput(model, widgets.Field{Name: "chart.formula", Label: kit.Msg("web.studio.field.figure"), Hidden: over(studio.OfFigure)}, form,
			func(d studio.Draft) string { return d.Chart.Formula }, func(d *studio.Draft, v string) { d.Chart.Formula = v }),
		design.ChoiceInput(model, widgets.Field{Name: "chart.categoryId", Label: kit.Msg("web.studio.field.category"), Hidden: over(studio.Spending)},
			func(d studio.Draft) string { return d.Chart.CategoryID }, func(d *studio.Draft, v string) { d.Chart.CategoryID = v }, choices("web.studio.any.category", model.Peek().Chart.CategoryID, form.Categories)),
		design.ChoiceInput(model, widgets.Field{Name: "chart.tag", Label: kit.Msg("web.studio.field.tag"), Hidden: over(studio.Spending)},
			func(d studio.Draft) string { return d.Chart.Tag }, func(d *studio.Draft, v string) { d.Chart.Tag = v }, words("web.studio.any.tag", form.Tags)),
		design.ChoiceInput(model, widgets.Field{Name: "chart.months", Label: kit.Msg("web.studio.field.months"), Hidden: over(studio.NetWorth, studio.Flow, studio.Spending, studio.OfFigure)},
			func(d studio.Draft) string { return strconv.Itoa(d.Chart.Months) }, func(d *studio.Draft, v string) { d.Chart.Months, _ = strconv.Atoi(v) }, numbers("web.studio.months", 6, 12, 24)),
	}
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
