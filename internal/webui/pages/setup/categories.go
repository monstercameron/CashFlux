// SPDX-License-Identifier: MIT

package setup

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
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

const categoriesPage = "/categories"

// startDraft is the set of categories as the form offers it.
type startDraft struct{ Lines []startLine }

type startLine struct {
	setup.Starter
	On bool
}

// change replaces one line and leaves the earlier draft as it was.
func (d *startDraft) change(i int, to func(*startLine)) {
	d.Lines = slices.Clone(d.Lines)
	to(&d.Lines[i])
}

func (d startDraft) picked() []setup.Starter {
	var out []setup.Starter
	for _, line := range d.Lines {
		if line.On {
			out = append(out, line.Starter)
		}
	}
	return out
}

// starterName is the name of a category of the set in the language of the page.
func starterName(ctx context.Context, starter setup.Starter) string {
	key := "web.setup.starter." + starter.Key
	if text := i18n.T(ctx, key); text != key {
		return text
	}
	return starter.Name
}

// categoryForm offers the set of the kernel with everything ticked. Its button says how many are added.
func (g *guide) categoryForm(ctx context.Context) h.Node {
	same := func(a, b setup.Page) bool { return slices.Equal(a.Starters, b.Starters) }
	return design.Anew(ctx, g.page, same, g.askCategories)
}

func (g *guide) askCategories(ctx context.Context, page setup.Page) h.Node {
	var initial startDraft
	for _, starter := range page.Starters {
		starter.Name = starterName(ctx, starter)
		initial.Lines = append(initial.Lines, startLine{Starter: starter, On: true})
	}
	var model *validate.TypedForm[startDraft]
	added := 0
	counted := func(key string, count int) string {
		return i18n.Plural(ctx, key, float64(count), design.Count("count", count))
	}
	return ask(ctx, g, asked[startDraft]{
		step: setup.Categories, initial: initial,
		fields: func(m *validate.TypedForm[startDraft]) []widgets.FormField[startDraft] {
			if model == nil {
				model = m // the first one is on the page
			}
			return startFields(m, initial.Lines)
		},
		save: func(ctx context.Context, d startDraft) (kernel.Receipt, error) {
			receipt, err := g.area.AddCategories(ctx, d.picked())
			added = len(receipt.Changes)
			return receipt, err
		},
		saveLabel: kit.Fn(func(t *rx.Track) string { return counted("web.setup.categories.save", len(model.Value(t).picked())) }),
		saved:     kit.Fn(func(*rx.Track) string { return counted("web.setup.categories.saved", added) }),
	})
}

// startFields are a box to tick for each category, and folded away a field for each name.
func startFields(m *validate.TypedForm[startDraft], lines []startLine) []widgets.FormField[startDraft] {
	var income, spending, names []widgets.FormField[startDraft]
	for i, line := range lines {
		box := design.SwitchInput(m, widgets.Field{Name: line.Key + ".on", Label: kit.Fn(func(t *rx.Track) string {
			if name := m.Value(t).Lines[i].Name; name != "" {
				return name
			}
			return line.Name
		})}, func(d startDraft) bool { return d.Lines[i].On }, func(d *startDraft, v bool) { d.change(i, func(l *startLine) { l.On = v }) })
		box.Kind = widgets.FieldCheckbox
		if line.Income {
			income = append(income, box)
		} else {
			spending = append(spending, box)
		}
		names = append(names, design.TextInput(m, widgets.Field{Name: line.Key, Label: kit.Lit(line.Name), Required: true,
			Hidden: func(t *rx.Track, _ func(string) string) bool { return !m.Value(t).Lines[i].On }},
			func(d startDraft) string { return d.Lines[i].Name }, func(d *startDraft, v string) { d.change(i, func(l *startLine) { l.Name = v }) }))
	}
	if len(lines) == 0 {
		return nil
	}
	// They come right under the title of the page, and a heading of the form is always an h4
	// (monstercameron/GoWebFrameWidgets#311).
	heading := func(id string) widgets.FormField[startDraft] {
		label := kit.Msg("web.setup.categories." + id)
		return widgets.FormField[startDraft]{Field: widgets.Field{Name: id, Label: label, Span: -1, Render: func(ctx context.Context, _ widgets.FieldBinding) h.Node {
			return h.H2(ds.PlateTitle, label.Node(ctx))
		}}}
	}
	return slices.Concat([]widgets.FormField[startDraft]{heading("income")}, income, []widgets.FormField[startDraft]{heading("spending")}, spending,
		design.FoldOpen(kit.Msg("web.setup.categories.names"), false, names...))
}
