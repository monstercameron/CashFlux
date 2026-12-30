// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// lastUsed stands for the workspace that was open last, because a choice needs a word.
const lastUsed = "last"

func (p *page) workspaces(ctx context.Context) h.Node {
	data := design.Read(ctx, p.area.Books)
	top := section{main: &widgets.Action{ID: "add", Label: kit.Msg("web.settings.book.add"), OnClick: p.open(design.OpenNew)}}
	return h.Fragment(
		top.draw(ctx, h.Fragment(
			h.P(ds.Prose, kit.Msg("web.settings.book.text").Node(ctx)),
			design.Load(ctx, design.LoadOpts[settings.Books]{Data: data, Lines: 3, View: p.books}),
		)),
		drawerOf(ctx, p, data, func(id string) kit.Text {
			if id == design.OpenNew {
				return kit.Msg("web.settings.book.add")
			}
			return kit.Msg("web.settings.book.rename")
		}, nil, func(ctx context.Context, now settings.Books, id string, close func()) h.Node {
			q := question[nameDraft]{
				fields: bookName, save: kit.Msg("web.settings.book.make"), done: kit.Msg("web.settings.book.added"), close: close,
				do: func(ctx context.Context, draft nameDraft) error {
					return p.area.AddBook(ctx, kernel.NewID(), draft.Name)
				},
			}
			if id != design.OpenNew {
				all := now.List
				i := slices.IndexFunc(all, func(b settings.Book) bool { return b.ID == id })
				if i < 0 {
					return design.Gone(ctx, close)
				}
				q.initial, q.save, q.done = nameDraft{all[i].Name}, kit.Msg("web.settings.book.save"), kit.Msg("web.settings.book.renamed")
				q.do = func(ctx context.Context, draft nameDraft) error { return p.area.RenameBook(ctx, id, draft.Name) }
			}
			return ask(ctx, p, q)
		}),
	)
}

type nameDraft struct{ Name string }

func bookName(model *validate.TypedForm[nameDraft]) []widgets.FormField[nameDraft] {
	return []widgets.FormField[nameDraft]{design.TextInput(model, widgets.Field{Name: "name", Label: kit.Msg("web.settings.book.name"), Required: true},
		func(d nameDraft) string { return d.Name }, func(d *nameDraft, v string) { d.Name = v })}
}

func (p *page) books(ctx context.Context, now rx.Getter[settings.Books]) h.Node {
	return h.Fragment(
		design.Rows(ctx, design.RowsOpts{Label: title(workspaces), Rows: func(t *rx.Track) []design.Row {
			var rows []design.Row
			for _, book := range now(t).List {
				rows = append(rows, p.bookRow(ctx, book))
			}
			return rows
		}}),
		h.If(func(t *rx.Track) bool { return len(now(t).List) > 1 }, func(ctx context.Context) h.Node {
			return controls(ctx, kit.Text{}, p.startWith(now))
		}),
	)
}

// startWith is the workspace that CashFlux opens with.
func (p *page) startWith(now rx.Getter[settings.Books]) control {
	return p.pick("book.start", func(t *rx.Track) string {
		if id := now(t).StartWith; id != "" {
			return id
		}
		return lastUsed
	}, func(_ context.Context, t *rx.Track) []kit.Option {
		out := []kit.Option{{Value: lastUsed, Label: kit.Msg("web.settings.book.last")}}
		for _, book := range now(t).List {
			out = append(out, kit.Option{Value: book.ID, Label: kit.Lit(book.Name)})
		}
		return out
	}, ofDevice(func(ctx context.Context, id string) error {
		if id == lastUsed {
			id = ""
		}
		return p.area.StartWith(ctx, id)
	}))
}

func (p *page) bookRow(ctx context.Context, book settings.Book) design.Row {
	row := design.Row{ID: book.ID, Title: book.Name, Detail: amounts(ctx, book.Amounts)}
	row.Menu = []widgets.MenuEntry{
		{ID: "rename", Label: kit.Msg("web.settings.book.rename"), OnSelect: p.open(book.ID)},
		{ID: "save", Label: kit.Msg("web.settings.copy.save"), OnSelect: p.saveFile(func(ctx context.Context) (settings.File, error) { return p.area.BookFile(ctx, book.ID) })},
	}
	if book.Open {
		row.Reading = i18n.T(ctx, "web.settings.book.open")
		return row
	}
	row.Actions = []widgets.Action{button("open-"+book.ID, "web.settings.book.switch", func() {
		p.act(kit.Msg("web.settings.book.switched", design.Named("name", book.Name)), func(ctx context.Context) error { return p.area.OpenBook(ctx, book.ID) }, nil)
	})}
	row.Menu = append(row.Menu, widgets.MenuEntry{ID: "remove", Label: kit.Msg("web.settings.book.remove"), Tone: widgets.ToneDanger, OnSelect: func() {
		p.act(kit.Msg("web.settings.book.removed", design.Named("name", book.Name)), func(ctx context.Context) error {
			_, err := p.area.RemoveBook(ctx, book.ID)
			return err
		}, nil)
	}})
	return row
}
