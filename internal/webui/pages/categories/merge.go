// SPDX-License-Identifier: MIT

package categories

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

type merge = categories.Merge

// merging moves everything from one category to another, and deletes the first.
func (p *page) merging(ctx context.Context, open record) h.Node {
	from := open.details
	into := rx.New("")
	return explained(ctx, kit.Msg("web.categories.merge.text", nameArg(from.Name)), func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[merge]{
			Initial: merge{FromID: from.ID, Stamp: from.Stamp, Into: open.panel.into, NewID: kernel.NewID()},
			Fields: func(m *validate.TypedForm[merge]) []widgets.FormField[merge] {
				return []widgets.FormField[merge]{p.intoField(m)}
			},
			Close: p.close,
			Save: func(ctx context.Context, m merge) (kernel.Receipt, error) {
				merged, err := p.area.Merge(ctx, m)
				into.Set(merged.Name)
				return merged.Receipt, err
			},
			SaveLabel: kit.Msg("web.categories.merge.save"),
			Saved: kit.Fn(func(t *rx.Track) string {
				return i18n.T(ctx, "web.categories.did.merge", i18n.Str("into", into.Get(t)))
			}),
		})
	})
}

func (p *page) intoField(m *validate.TypedForm[merge]) widgets.FormField[merge] {
	return design.PickInput(m, widgets.Field{Name: "into", Label: kit.Msg("web.categories.merge.into"), Help: kit.Msg("web.categories.merge.intoHelp"), Required: true},
		func(m merge) string { return m.Into }, func(m *merge, v string) { m.Into = v },
		func(ctx context.Context, m merge) ([]kit.Option, error) {
			return p.choices(ctx, categories.Ask{For: categories.Into, ID: m.FromID})
		}, design.Free)
}

// cleared are the unused categories to delete.
type cleared struct{ IDs []string }

func (p *page) clearing(ctx context.Context, unused []categories.Choice) h.Node {
	return explained(ctx, kit.Msg("web.categories.unused.text"), func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[cleared]{
			Fields: func(m *validate.TypedForm[cleared]) []widgets.FormField[cleared] {
				return []widgets.FormField[cleared]{design.ListInput(m, widgets.Field{Name: "ids", Label: kit.Msg("web.categories.unused.list")},
					func(c cleared) []string { return c.IDs }, func(c *cleared, v []string) { c.IDs = v }, asOptions(ctx, unused))}
			},
			Close:     p.close,
			Save:      func(ctx context.Context, c cleared) (kernel.Receipt, error) { return p.area.RemoveUnused(ctx, c.IDs) },
			SaveLabel: kit.Msg("web.categories.unused.save"), Saved: kit.Msg("web.categories.did.unused"),
		})
	})
}

// explained puts a sentence above a form.
func explained(ctx context.Context, text kit.Text, form func(context.Context) h.Node) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node { return h.P(ds.Prose, text.Node(ctx)) }, form,
	}})
}
