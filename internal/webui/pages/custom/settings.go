// SPDX-License-Identifier: MIT

package custom

import (
	"context"
	"errors"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// openSettings is the word in ?open= for the form of the page. Studio's list of pages leads to it too.
const openSettings = "settings"

// settings changes the name of the page, the sentence at its top and whether the menu has it.
func (p *custom) settings(ctx context.Context, close func()) h.Node {
	return design.Anew(ctx, p.row, nil, func(ctx context.Context, row pages.Row) h.Node { return p.form(ctx, row, close) })
}

// row is the page among the others, as it is now, and empty when it is gone.
func (p *custom) row(t *rx.Track) pages.Row {
	now, _ := p.data.Get(t)
	all, _ := p.list.Get(t)
	if i := slices.IndexFunc(all.Pages, func(row pages.Row) bool { return row.ID == now.ID }); i >= 0 {
		return all.Pages[i]
	}
	return pages.Row{}
}

func (p *custom) form(ctx context.Context, now pages.Row, close func()) h.Node {
	if now.ID == "" {
		return design.Gone(ctx, close)
	}
	at := func(list pages.List) int {
		return slices.IndexFunc(list.Pages, func(row pages.Row) bool { return row.ID == now.ID })
	}
	saveOver := func(stamp kernel.Stamp) func(context.Context, pages.Draft) (kernel.Receipt, error) {
		return func(ctx context.Context, draft pages.Draft) (kernel.Receipt, error) {
			return p.area.Edit(ctx, pages.Edit{Draft: draft, Stamp: stamp})
		}
	}
	return design.Editor(ctx, design.EditorOpts[pages.Draft]{
		Initial: now.Draft, Fields: fieldsIn(ctx), Close: close,
		SaveLabel: kit.Msg("web.custom.form.save"), Saved: kit.Msg("web.custom.saved"), Save: saveOver(now.Stamp),
		Reload: func(ctx context.Context) (pages.Draft, func(context.Context, pages.Draft) (kernel.Receipt, error), error) {
			newest, err := p.area.List(ctx)
			if err != nil {
				return pages.Draft{}, nil, err
			}
			i := at(newest)
			if i < 0 {
				return pages.Draft{}, nil, kernel.ErrNotFound
			}
			return newest.Pages[i].Draft, saveOver(newest.Pages[i].Stamp), nil
		},
		Says: func(ctx context.Context, draft pages.Draft) ([]design.Sentence, error) {
			var out []design.Sentence
			slug, slugErr := p.area.Address(ctx, draft.Name, draft.ID)
			if slugErr == nil && slug != "" && slug != now.Slug {
				out = append(out, design.Say("web.custom.form.address", design.Word("address", "/p/"+slug)))
			}
			opening, prevErr := p.area.PreviewOpening(ctx, draft.Opening)
			if prevErr == nil {
				out = append(out, previewSentences(ctx, opening)...)
			}
			if len(out) > 0 {
				return out, nil
			}
			return nil, errors.Join(slugErr, prevErr)
		},
		Links:       []widgets.Action{{ID: "figures", Label: kit.Msg("web.custom.form.figures"), Href: "/studio?view=figures"}},
		RemoveLabel: kit.Msg("web.custom.form.remove"), Removed: kit.Msg("web.custom.removed"),
		Remove: func(ctx context.Context) (kernel.Receipt, error) { return p.area.Remove(ctx, now.ID) },
	})
}

func previewSentences(ctx context.Context, opening pages.Opening) []design.Sentence {
	switch opening.State {
	case pages.Ready:
		if len(opening.Words) == 0 {
			return nil
		}
		parts := make([]design.Part, 0, len(opening.Words)+1)
		parts = append(parts, design.Word("", i18n.T(ctx, "web.custom.form.preview")+" "))
		parts = append(parts, written(opening.Words).Parts...)
		out := []design.Sentence{design.Written(parts...)}
		if missing := opening.Missing; len(missing) > 0 {
			out = append(out, design.Say("web.custom.answer.missing", design.Word("currencies", design.Listed(ctx, missing))))
		}
		return out
	case pages.Gone:
		return []design.Sentence{design.Say("web.custom.answer.gone")}
	case pages.Failed:
		return []design.Sentence{design.Say("web.custom.answer.failed")}
	}
	return nil
}

func fieldsIn(ctx context.Context) func(*validate.TypedForm[pages.Draft]) []widgets.FormField[pages.Draft] {
	example := i18n.Str("example", "{{cashflow_net}}")
	return func(model *validate.TypedForm[pages.Draft]) []widgets.FormField[pages.Draft] {
		return []widgets.FormField[pages.Draft]{
			design.TextInput(model, widgets.Field{Name: "name", Label: kit.Msg("web.custom.form.name"), Required: true},
				func(d pages.Draft) string { return d.Name }, func(d *pages.Draft, v string) { d.Name = v }),
			design.TextInput(model, widgets.Field{Name: "opening", Kind: widgets.FieldTextarea, Label: kit.Msg("web.custom.form.opening"), Help: kit.Lit(i18n.T(ctx, "web.custom.form.openingHelp", example))},
				func(d pages.Draft) string { return d.Opening }, func(d *pages.Draft, v string) { d.Opening = v }),
			design.SwitchInput(model, widgets.Field{Name: "menu", Label: kit.Msg("web.custom.form.menu")},
				func(d pages.Draft) bool { return !d.Hidden }, func(d *pages.Draft, v bool) { d.Hidden = !v }),
		}
	}
}
