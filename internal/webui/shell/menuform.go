// SPDX-License-Identifier: MIT

package shell

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/menu"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// groupForm is a group of the menu as the form has it: the pages to tick, and the typed addresses.
type groupForm struct {
	ID, Name string
	Layout   menu.Layout
	Pages    []string
	Links    []menu.DraftEntry
}

// draft puts the entries in the order they had. New ones come last.
func (f groupForm) draft(order []menu.Entry) menu.Draft {
	out := menu.Draft{ID: f.ID, Name: f.Name, Layout: f.Layout}
	for _, id := range f.Pages {
		out.Entries = append(out.Entries, menu.DraftEntry{ID: id})
	}
	out.Entries = append(out.Entries, f.Links...)
	place := func(id string) int {
		if at := slices.IndexFunc(order, func(e menu.Entry) bool { return e.ID == id }); at >= 0 {
			return at
		}
		return len(order)
	}
	slices.SortStableFunc(out.Entries, func(a, b menu.DraftEntry) int { return place(a.ID) - place(b.ID) })
	return out
}

func formOf(g menu.Group) groupForm {
	out := groupForm{ID: g.ID, Name: g.Name, Layout: g.Layout}
	for _, e := range g.Entries {
		if e.Page {
			out.Pages = append(out.Pages, e.ID)
		} else {
			out.Links = append(out.Links, menu.DraftEntry{ID: e.ID, Name: e.Name, Address: e.Address})
		}
	}
	return out
}

// form makes a group, or changes the one with the ID view. It leads back to the list.
func (a *arranged) form(ctx context.Context, view string) h.Node {
	back := func() {
		a.back.asked.Store(true)
		a.view.Set(listing)
	}
	m, _ := a.now(rx.Untracked())
	o := design.EditorOpts[groupForm]{
		Initial: groupForm{ID: kernel.NewID()}, Fields: groupFields(ctx, m.Pages), Close: back,
		SaveLabel: kit.Msg("web.menu.form.add"), Saved: kit.Msg("web.menu.did.add"),
		Save: func(ctx context.Context, f groupForm) (kernel.Receipt, error) {
			return a.area.AddGroup(ctx, f.draft(nil))
		},
	}
	if view != addition {
		g, _, found := foundMenu{m}.place(view, "")
		if !found {
			return design.Gone(ctx, back)
		}
		o.Initial, o.SaveLabel, o.Saved = formOf(g), kit.Msg("web.menu.form.save"), kit.Msg("web.menu.did.edit")
		o.Save = func(ctx context.Context, f groupForm) (kernel.Receipt, error) {
			return a.area.EditGroup(ctx, f.draft(g.Entries))
		}
	}
	return design.Editor(ctx, o)
}

func groupFields(_ context.Context, pages []menu.Entry) func(*validate.TypedForm[groupForm]) []widgets.FormField[groupForm] {
	options := make([]kit.Option, len(pages))
	for i, page := range pages {
		options[i] = kit.Option{Value: page.ID, Label: entryName(page)}
	}
	var layouts []kit.Option
	for _, layout := range menu.Layouts() {
		layouts = append(layouts, kit.Option{Value: string(layout), Label: layoutName(layout)})
	}
	return func(m *validate.TypedForm[groupForm]) []widgets.FormField[groupForm] {
		return []widgets.FormField[groupForm]{
			design.TextInput(m, widgets.Field{Name: "name", Label: kit.Msg("web.menu.form.name"), Required: true},
				func(f groupForm) string { return f.Name }, func(f *groupForm, v string) { f.Name = v }),
			design.ChoiceInput(m, widgets.Field{Name: "layout", Label: kit.Msg("web.menu.layout")},
				func(f groupForm) string { return string(f.Layout) }, func(f *groupForm, v string) { f.Layout = menu.Layout(v) }, layouts),
			design.ListInput(m, widgets.Field{Name: "entries", Label: kit.Msg("web.menu.form.pages"), Placeholder: kit.Msg("web.menu.form.choose")},
				func(f groupForm) []string { return f.Pages }, func(f *groupForm, v []string) { f.Pages = v }, options),
			design.EntriesInput(m, widgets.Field{Name: "links", Label: kit.Msg("web.menu.form.links"), Help: kit.Msg("web.menu.form.linksHelp")},
				func(f groupForm) []menu.DraftEntry { return f.Links }, func(f *groupForm, v []menu.DraftEntry) { f.Links = v },
				func() menu.DraftEntry { return menu.DraftEntry{ID: kernel.NewID()} }, linkFields, design.EntriesOpts[menu.DraftEntry]{Add: kit.Msg("web.menu.form.link")}),
		}
	}
}

func linkFields(m *validate.TypedForm[menu.DraftEntry]) []widgets.FormField[menu.DraftEntry] {
	return []widgets.FormField[menu.DraftEntry]{
		design.TextInput(m, widgets.Field{Name: "name", Label: kit.Msg("web.menu.form.link.name"), Required: true},
			func(e menu.DraftEntry) string { return e.Name }, func(e *menu.DraftEntry, v string) { e.Name = v }),
		design.TextInput(m, widgets.Field{Name: "address", Label: kit.Msg("web.menu.form.link.address"), Required: true},
			func(e menu.DraftEntry) string { return e.Address }, func(e *menu.DraftEntry, v string) { e.Address = v }),
	}
}
