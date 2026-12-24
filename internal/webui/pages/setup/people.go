// SPDX-License-Identifier: MIT

package setup

import (
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// personForm asks for a name. The first one is the person's own.
func (g *guide) personForm(ctx context.Context) h.Node {
	id := kernel.NewID()
	label := kit.Fn(func(t *rx.Track) string {
		if page, _ := g.data.Get(t); len(page.People) == 0 {
			return i18n.T(ctx, "web.setup.people.yours")
		}
		return i18n.T(ctx, "web.setup.name")
	})
	return ask(ctx, g, asked[string]{
		step: setup.People,
		fields: func(m *validate.TypedForm[string]) []widgets.FormField[string] {
			return []widgets.FormField[string]{design.TextInput(m, widgets.Field{Name: "name", Label: label, Required: true},
				func(name string) string { return name }, func(name *string, v string) { *name = v })}
		},
		save: func(ctx context.Context, name string) (kernel.Receipt, error) { return g.area.AddPerson(ctx, id, name) },
	})
}

func (g *guide) peopleList(ctx context.Context) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.setup.people"), Rows: design.Field(g.data, func(page setup.Page) []design.Row {
		out := make([]design.Row, len(page.People))
		for i, person := range page.People {
			out[i] = design.Row{ID: person.ID, Title: person.Name, Href: "/household?open=" + url.QueryEscape(person.ID)}
		}
		return out
	})})
}
