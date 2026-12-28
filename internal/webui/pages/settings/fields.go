// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func (p *page) fields(ctx context.Context) h.Node {
	data := design.Read(ctx, p.area.Fields)
	add := widgets.Action{ID: "add", Label: kit.Msg("web.settings.field.add"), OnClick: p.open(design.OpenNew)}
	top := section{
		viewOnly: func(t *rx.Track) bool { now, ok := data.Get(t); return ok && !now.CanEdit },
		main:     &add, mainWhen: design.Field(data, func(f settings.Fields) bool { return f.CanEdit && len(f.Groups) > 0 }),
	}
	return h.Fragment(
		p.belowTitle(func(ctx context.Context) h.Node {
			return top.draw(ctx, design.Load(ctx, design.LoadOpts[settings.Fields]{
				Data: data, Lines: 4, Empty: func(f settings.Fields) bool { return f.CanEdit && len(f.Groups) == 0 },
				EmptyView: &widgets.EmptyOpts{
					Title: kit.Msg("web.settings.field.empty"), Text: kit.Msg("web.settings.field.empty.text"), HeadingLevel: topicHeadingLevel(ctx),
					Actions: []widgets.Action{add},
				},
				View: fieldList,
			}))
		}),
		drawerOf(ctx, p, data, func(id string) kit.Text {
			if id == design.OpenNew {
				return kit.Msg("web.settings.field.add")
			}
			return kit.Msg("web.settings.field.edit")
		}, nil, func(ctx context.Context, now settings.Fields, id string, close func()) h.Node {
			return p.fieldForm(ctx, now, id, close)
		}),
	)
}

func fieldList(ctx context.Context, now rx.Getter[settings.Fields]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: title(fields), Groups: func(t *rx.Track) []design.Group {
		all := now(t)
		groups := make([]design.Group, len(all.Groups))
		for i, group := range all.Groups {
			groups[i] = design.Group{ID: group.For, Title: i18n.T(ctx, "web.settings.record."+group.For)}
			for _, field := range group.Fields {
				kind := i18n.Str("kind", i18n.T(ctx, "web.settings.field.kind."+string(field.Kind)))
				row := design.Row{ID: field.ID, Title: field.Name, Detail: i18n.T(ctx, "web.settings.field.optional", kind)}
				if field.Required {
					row.Detail = i18n.T(ctx, "web.settings.field.required", kind)
				}
				if all.CanEdit {
					row.Href = "?" + design.OpenKey + "=" + field.ID
				}
				groups[i].Rows = append(groups[i].Rows, row)
			}
		}
		return groups
	}})
}

func (p *page) fieldForm(ctx context.Context, now settings.Fields, id string, close func()) h.Node {
	if !now.CanEdit {
		return viewOnlyDrawer(ctx, close)
	}
	o := design.EditorOpts[settings.FieldDraft]{
		Initial: settings.FieldDraft{ID: kernel.NewID(), For: "transaction", Kind: settings.FieldText}, Close: close,
		SaveLabel: kit.Msg("web.settings.field.save"), Saved: kit.Msg("web.settings.field.added"),
		Fields: func(model *validate.TypedForm[settings.FieldDraft]) []widgets.FormField[settings.FieldDraft] {
			return fieldFields(model, now, id == design.OpenNew)
		},
		Save: func(ctx context.Context, draft settings.FieldDraft) (kernel.Receipt, error) {
			return p.then(p.area.AddField(ctx, draft))
		},
	}
	if id == design.OpenNew {
		return design.Editor(ctx, o)
	}
	for _, group := range now.Groups {
		for _, field := range group.Fields {
			if field.ID != id {
				continue
			}
			o.Initial, o.Stored, o.Saved = field.FieldDraft, true, kit.Msg("web.settings.field.saved")
			o.Save = func(ctx context.Context, draft settings.FieldDraft) (kernel.Receipt, error) {
				return p.then(p.area.EditField(ctx, settings.FieldEdit{FieldDraft: draft, Stamp: field.Stamp}))
			}
			if !field.InFormula {
				o.RemoveLabel = kit.Msg("web.settings.field.remove")
				o.Removed = kit.Fn(func(*rx.Track) string {
					return counted(ctx, "field.removed", field.Used)
				})
				o.Remove = func(ctx context.Context) (kernel.Receipt, error) { return p.then(p.area.RemoveField(ctx, id)) }
			}
			return design.Editor(ctx, o)
		}
	}
	return design.Gone(ctx, close)
}

func fieldFields(model *validate.TypedForm[settings.FieldDraft], now settings.Fields, added bool) []widgets.FormField[settings.FieldDraft] {
	fixed := func(*rx.Track) bool { return !added }
	kinds := options("web.settings.field.kind.", string(settings.FieldText), string(settings.FieldNumber), string(settings.FieldDate),
		string(settings.FieldYesNo), string(settings.FieldChoice))
	return []widgets.FormField[settings.FieldDraft]{
		design.TextInput(model, widgets.Field{Name: "name", Label: kit.Msg("web.settings.field.name"), Required: true},
			func(d settings.FieldDraft) string { return d.Name }, func(d *settings.FieldDraft, v string) { d.Name = v }),
		design.ChosenInput(model, widgets.Field{Name: "for", Label: kit.Msg("web.settings.field.for"), Disabled: fixed},
			func(d settings.FieldDraft) string { return d.For }, func(d *settings.FieldDraft, v string) { d.For = v },
			options("web.settings.record.", now.Records...)),
		design.ChosenInput(model, widgets.Field{Name: "kind", Label: kit.Msg("web.settings.field.kind"), Disabled: fixed},
			func(d settings.FieldDraft) string { return string(d.Kind) }, func(d *settings.FieldDraft, v string) { d.Kind = settings.FieldKind(v) }, kinds),
		design.TextInput(model, widgets.Field{
			Name: "choices", Kind: widgets.FieldTextarea, Label: kit.Msg("web.settings.field.choices"), Help: kit.Msg("web.settings.field.choices.help"),
			Hidden: func(_ *rx.Track, values func(string) string) bool {
				return values("kind") != string(settings.FieldChoice)
			},
		}, func(d settings.FieldDraft) string { return strings.Join(d.Choices, "\n") }, func(d *settings.FieldDraft, v string) { d.Choices = lines(v) }),
		design.SwitchInput(model, widgets.Field{Name: "required", Label: kit.Msg("web.settings.field.must")},
			func(d settings.FieldDraft) bool { return d.Required }, func(d *settings.FieldDraft, v bool) { d.Required = v }),
		design.TextInput(model, widgets.Field{Name: "key", Label: kit.Msg("web.settings.field.key"), Help: kit.Msg("web.settings.field.key.help")},
			func(d settings.FieldDraft) string { return d.Key }, func(d *settings.FieldDraft, v string) { d.Key = v }),
	}
}
