// SPDX-License-Identifier: MIT

package accounts

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// directory is a drawer with a short list of things that have a name, and a button to add one.
type directory struct {
	// word names the list in the address and in the copy: "group", "bank".
	word, listID string
	rows         rx.Getter[[]design.Row]
	canEdit      rx.Getter[bool]
}

func (p *page) directory(ctx context.Context, d directory) h.Node {
	copied := "web.accounts." + d.word
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(context.Context) h.Node {
			asks, none := kit.Msg(copied+".text").Getter(ctx), kit.Msg(copied+".empty").Getter(ctx)
			return quiet(func(t *rx.Track) string {
				switch {
				case d.canEdit(t):
					return asks(t)
				case len(d.rows(t)) == 0:
					return none(t)
				}
				return "" // the list speaks for itself, and who can only look is asked for nothing
			})
		},
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return len(d.rows(t)) > 0 }, func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Label: drawerLabel(d.listID), Plain: true, Rows: d.rows})
			})
		},
		func(context.Context) h.Node {
			return h.If(d.canEdit, func(ctx context.Context) h.Node {
				return h.Div(design.Button(ctx, kit.ButtonOpts{
					Common: kit.Common{ID: d.word + "-add"}, Label: kit.Msg(copied + ".add"), Variant: kit.Outline,
					OnClick: func() { p.open(panel{verb: openVerb, id: d.listID, sub: design.OpenNew}) },
				}))
			})
		},
	}})
}

func drawerLabel(id string) kit.Text { return kit.Msg("web.accounts." + titles[id]) }

// named is one line of a directory: a name, how many accounts belong to it, and how many of them are archived.
func (p *page) named(ctx context.Context, listID, id, name string, held, archived int, canEdit bool) design.Row {
	row := design.Row{ID: id, Title: name, Facts: []design.Fact{{Text: i18n.T(ctx, "web.accounts.entry.none")}}}
	if held > 0 {
		row.Facts[0].Text = design.Plural(ctx, "web.accounts.entry.accounts", held)
	}
	if archived > 0 {
		row.Facts = append(row.Facts, design.Fact{Text: design.Plural(ctx, "web.accounts.entry.archived", archived)})
	}
	if canEdit {
		at := panel{verb: openVerb, id: listID, sub: id}
		row.Href = at.href()
		row.Actions = []widgets.Action{p.inPlace(at, widgets.Action{ID: "edit", Label: kit.Msg("web.accounts.entry.edit"), Variant: kit.Ghost})}
		row.ActionLabels = []kit.Text{kit.Msg("web.accounts.entry.editOf", design.Named("name", name))}
	}
	return row
}

func (p *page) groupList(ctx context.Context) h.Node {
	open := p.follow(ctx)
	return p.directory(ctx, directory{word: "group", listID: groupsID, canEdit: func(t *rx.Track) bool { return open(t).groups.CanEdit }, rows: func(t *rx.Track) []design.Row {
		var out []design.Row
		groups := open(t).groups
		for _, group := range groups.Rows {
			out = append(out, p.named(ctx, groupsID, group.ID, group.Name, group.Accounts, group.Archived, groups.CanEdit))
		}
		return out
	}})
}

func (p *page) groupForm(ctx context.Context, form accounts.GroupForm) h.Node {
	adds := form.ID == ""
	if adds {
		form.ID = kernel.NewID()
	}
	o := design.EditorOpts[accounts.GroupDraft]{
		Initial: form.GroupDraft, Fields: groupFields(ctx, form.Choices), Close: p.back,
		Save: p.area.AddGroup, SaveLabel: kit.Msg("web.accounts.group.add"), Saved: kit.Msg("web.accounts.group.added"),
	}
	if !adds {
		o.Stored, o.Save, o.SaveLabel = true, p.saveGroup(form), kit.Text{}
		o.RemoveLabel, o.Removed = kit.Msg("web.accounts.group.remove"), removed("group", len(form.AccountIDs)+form.Archived)
		o.Remove = func(ctx context.Context) (kernel.Receipt, error) { return p.area.RemoveGroup(ctx, form.ID) }
	}
	return design.Editor(ctx, o)
}

// removed says that a group or a bank is gone, and that its accounts are not, when it had any.
func removed(word string, accounts int) kit.Text {
	key := "web.accounts." + word + ".removed"
	if accounts == 0 {
		key += ".empty"
	}
	return kit.Msg(key)
}

func (p *page) saveGroup(form accounts.GroupForm) func(context.Context, accounts.GroupDraft) (kernel.Receipt, error) {
	return func(ctx context.Context, draft accounts.GroupDraft) (kernel.Receipt, error) {
		return p.area.EditGroup(ctx, accounts.GroupEdit{GroupDraft: draft, Stamp: form.Stamp})
	}
}

func groupFields(ctx context.Context, choices []accounts.GroupChoice) func(*validate.TypedForm[accounts.GroupDraft]) []widgets.FormField[accounts.GroupDraft] {
	options := make([]kit.Option, len(choices))
	for i, choice := range choices {
		name := accountName(ctx, choice.Name)
		options[i] = kit.Option{Value: choice.AccountID, Label: kit.Lit(name)}
		if choice.OtherGroup != "" {
			options[i].Label = kit.Lit(i18n.T(ctx, "web.accounts.group.elsewhere", design.Named("account", name), design.Named("group", choice.OtherGroup)))
		}
	}
	return func(m *validate.TypedForm[accounts.GroupDraft]) []widgets.FormField[accounts.GroupDraft] {
		return []widgets.FormField[accounts.GroupDraft]{
			design.TextInput(m, widgets.Field{Name: "name", Label: kit.Msg("web.accounts.group.name"), Required: true},
				func(d accounts.GroupDraft) string { return d.Name }, func(d *accounts.GroupDraft, v string) { d.Name = v }),
			design.ListInput(m, widgets.Field{Name: "accounts", Label: kit.Msg("web.accounts.group.accounts")},
				func(d accounts.GroupDraft) []string { return d.AccountIDs }, func(d *accounts.GroupDraft, v []string) { d.AccountIDs = v }, options),
		}
	}
}
