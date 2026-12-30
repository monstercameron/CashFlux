// SPDX-License-Identifier: MIT

package rules

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// merchants are the names the household chose, with the search above them.
func (p *page) merchants(ctx context.Context, names rx.Getter[rules.Names]) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return names(t).Count > 0 }, func(ctx context.Context) h.Node {
				return design.Filters(ctx, p.rc, design.FiltersOpts{Search: kit.Msg("web.rules.search.names"), KeepSearch: true})
			})
		},
		func(context.Context) h.Node { return p.nameList(names) },
	}})
}

type nameListKey struct {
	state   found
	canEdit bool
}

func (p *page) nameList(names rx.Getter[rules.Names]) h.Node {
	return h.Key(func(t *rx.Track) nameListKey {
		now := names(t)
		key := nameListKey{state: something, canEdit: now.CanEdit}
		switch {
		case now.Count == 0:
			key.state = nothingYet
		case now.Matching == 0:
			key.state = noMatch
		}
		return key
	}, func(ctx context.Context, now nameListKey) h.Node {
		switch now.state {
		case nothingYet:
			o := widgets.EmptyOpts{HeadingLevel: 2, Title: kit.Msg("web.rules.names.emptyTitle"), Text: kit.Msg("web.rules.names.emptyText")}
			if now.canEdit {
				o.Actions = []widgets.Action{p.addName(kit.Primary)}
			}
			return design.EmptyState(ctx, o)
		case noMatch:
			return p.noMatch(ctx, nil)
		}
		return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.rules.view.names"), Groups: func(t *rx.Track) []design.Group {
			return []design.Group{p.nameGroup(ctx, names(t))}
		}})
	})
}

func (p *page) addName(variant kit.Variant) widgets.Action {
	return widgets.Action{ID: "add-name", Label: kit.Msg("web.rules.names.add"), Variant: variant, OnClick: func() { p.open(panel{verb: openVerb, id: design.OpenNew}) }}
}

func (p *page) nameGroup(ctx context.Context, names rules.Names) design.Group {
	out := design.Group{ID: "names", Title: say(ctx, "names.list"), Count: names.Matching}
	if names.CanEdit {
		add := p.addName(kit.Outline)
		out.Action = &add
	}
	for _, name := range names.Names {
		row := design.Row{
			ID: name.ID, Title: name.Shown, Detail: say(ctx, "names.from", design.Named("name", name.Raw)),
			Reading: plural(ctx, "names.count", name.Transactions),
		}
		if names.CanEdit {
			row.Href = panel{names: true, verb: openVerb, id: name.ID}.href()
			row.Menu = []widgets.MenuEntry{{ID: "edit", Label: kit.Msg("web.rules.do.edit")}, {ID: "remove", Label: kit.Msg("web.rules.names.remove")}}
			row.OnMenu = func(chosen string) { p.chooseName(name.ID, chosen) }
		}
		out.Rows = append(out.Rows, row)
	}
	return out
}

func (p *page) chooseName(id, chosen string) {
	if chosen == "edit" {
		p.open(panel{verb: openVerb, id: id})
		return
	}
	p.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.RemoveName(ctx, id) },
		Done: kit.Msg("web.rules.did.nameRemove"),
	})
}

// naming is the form for a name, with the ones before it below.
func (p *page) naming(ctx context.Context, name rules.NameDetails) h.Node {
	id := name.Draft.ID
	o := design.EditorOpts[rules.NameDraft]{
		Initial: name.Draft, Fields: nameFields(name), Says: p.saysName, Save: p.area.SaveName, SaveLabel: kit.Msg("web.rules.names.save"),
		Saved: kit.Msg("web.rules.did.name"), Close: p.close,
	}
	if id == "" {
		o.Initial.ID, o.Saved = kernel.NewID(), kit.Msg("web.rules.did.nameAdd")
		return design.Editor(ctx, o)
	}
	o.Reload = func(ctx context.Context) (rules.NameDraft, func(context.Context, rules.NameDraft) (kernel.Receipt, error), error) {
		newest, err := p.area.Name(ctx, id)
		return newest.Draft, p.area.SaveName, err
	}
	o.RemoveLabel, o.Removed = kit.Msg("web.rules.names.remove"), kit.Msg("web.rules.did.nameRemove")
	o.Remove = func(ctx context.Context) (kernel.Receipt, error) { return p.area.RemoveName(ctx, id) }
	parts := []func(context.Context) h.Node{func(ctx context.Context) h.Node { return design.Editor(ctx, o) }}
	if len(name.Earlier) > 0 {
		parts = append(parts, func(ctx context.Context) h.Node { return p.earlier(ctx, name.Earlier) })
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: parts})
}

// earlier are the names a merchant had before.
func (p *page) earlier(ctx context.Context, names []rules.EarlierName) h.Node {
	return design.Record(ctx, design.RecordOpts{Sections: []design.Section{{Title: kit.Msg("web.rules.names.old"), Body: func(ctx context.Context) h.Node {
		items := make([]widgets.Description, len(names))
		for i, name := range names {
			until := design.Day(ctx, name.Until, design.Today(ctx))
			items[i] = widgets.Description{Term: kit.Lit(name.Name), Value: kit.Msg("web.rules.names.until", i18n.Str("day", until))}
		}
		return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Items: items, Inline: true})
	}}}})
}

// nameFields are the two names. What stands on statements can only be chosen for a new one.
func nameFields(name rules.NameDetails) func(*validate.TypedForm[rules.NameDraft]) []widgets.FormField[rules.NameDraft] {
	raw := widgets.Field{Name: "raw", Label: kit.Msg("web.rules.names.raw"), Required: true}
	get, set := func(d rules.NameDraft) string { return d.Raw }, func(d *rules.NameDraft, v string) { d.Raw = v }
	return func(m *validate.TypedForm[rules.NameDraft]) []widgets.FormField[rules.NameDraft] {
		shown := design.TextInput(m, widgets.Field{Name: "shown", Label: kit.Msg("web.rules.names.show"), Required: true},
			func(d rules.NameDraft) string { return d.Shown }, func(d *rules.NameDraft, v string) { d.Shown = v })
		if name.Draft.ID != "" {
			raw.Disabled, raw.Required = rx.Const(true), false
			return []widgets.FormField[rules.NameDraft]{shown, design.TextInput(m, raw, get, set)}
		}
		return []widgets.FormField[rules.NameDraft]{design.PickInput(m, raw, get, set, texts[rules.NameDraft](name.Merchants), design.Free), shown}
	}
}

// texts offers names that stand for themselves.
func texts[T any](from []rules.Choice) func(context.Context, T) ([]kit.Option, error) {
	return func(context.Context, T) ([]kit.Option, error) {
		out := make([]kit.Option, len(from))
		for i, choice := range from {
			out[i] = kit.Option{Value: choice.Name, Label: kit.Lit(choice.Name)}
		}
		return out, nil
	}
}
