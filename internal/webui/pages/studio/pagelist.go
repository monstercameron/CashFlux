// SPDX-License-Identifier: MIT

package studio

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
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// pageList is every page the household has made, in the order of the menu.
func (p *page) pageList(ctx context.Context) h.Node {
	add := widgets.EmptyOpts{Title: kit.Msg("web.studio.pages.empty"), Text: kit.Msg("web.studio.pages.empty.text"), HeadingLevel: 2}
	if p.canEdit(rx.Untracked()) {
		add.Actions = []widgets.Action{{ID: "add", Label: kit.Msg("web.studio.add.pages"), OnClick: p.add}}
	}
	return design.Load(ctx, design.LoadOpts[pagesResult]{
		Data: p.own, Lines: 4,
		Empty: func(res pagesResult) bool { return res.loaded && len(res.list.Pages) == 0 }, EmptyView: &add,
		View: func(ctx context.Context, res rx.Getter[pagesResult]) h.Node {
			return h.IfElse(func(t *rx.Track) bool { return res(t).loaded }, func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.studio.view.pages"), Rows: func(t *rx.Track) []design.Row {
					now := res(t).list
					rows := make([]design.Row, len(now.Pages))
					for i, one := range now.Pages {
						rows[i] = p.pageRow(ctx, one, now.CanEdit)
					}
					return rows
				}})
			}, func(ctx context.Context) h.Node {
				return widgets.Skeleton(ctx, widgets.SkeletonOpts{Lines: 4})
			})
		},
	})
}

func pageHref(slug string) string { return "/p/" + slug }

func (p *page) pageRow(ctx context.Context, one pages.Row, canEdit bool) design.Row {
	row := design.Row{
		ID: one.ID, Title: one.Name, Href: pageHref(one.Slug),
		Facts: []design.Fact{{Text: design.Plural(ctx, "web.studio.page.tiles", one.Tiles)}},
	}
	if one.Hidden {
		row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.studio.page.hidden")})
	}
	if !canEdit {
		return row
	}
	entry := func(id string, does func()) widgets.MenuEntry {
		return widgets.MenuEntry{ID: id, Label: kit.Msg("web.studio.page." + id), OnSelect: does}
	}
	move := func(neighbour string) func() {
		return func() {
			p.do.Run(design.RunOpts{
				Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.Pages.Move(ctx, one.ID, neighbour) },
				Done: kit.Msg("web.studio.page.moved"),
			})
		}
	}
	row.Menu = []widgets.MenuEntry{entry("change", func() { p.rc.Navigate(pageHref(one.Slug) + "?open=settings") })}
	if one.Above != "" {
		row.Menu = append(row.Menu, entry("up", move(one.Above)))
	}
	if one.Below != "" {
		row.Menu = append(row.Menu, entry("down", move(one.Below)))
	}
	shows := "hide"
	if one.Hidden {
		shows = "show"
	}
	row.Menu = append(row.Menu, entry(shows, func() { p.hidePage(one, !one.Hidden) }), entry("delete", func() {
		p.do.Run(design.RunOpts{
			Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.Pages.Remove(ctx, one.ID) },
			Done: kit.Msg("web.studio.page.deleted"),
		})
	}))
	return row
}

// hidePage takes a page out of the menu or puts it back. It still opens by its address.
func (p *page) hidePage(one pages.Row, hidden bool) {
	done := "web.studio.page.shown"
	if hidden {
		done = "web.studio.page.gone"
	}
	draft := one.Draft
	draft.Hidden = hidden
	p.do.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			return p.Pages.Edit(ctx, pages.Edit{Draft: draft, Stamp: one.Stamp})
		},
		Done: kit.Msg(done),
	})
}

// pageForm adds a page and opens it with the tile arranger ready.
func (p *page) pageForm(ctx context.Context) h.Node {
	leads := ""
	return design.Editor(ctx, design.EditorOpts[pages.Draft]{
		Title: kit.Msg("web.studio.page.new"), Initial: pages.Draft{ID: kernel.NewID()},
		SaveLabel: kit.Msg("web.studio.page.save"), Saved: kit.Msg("web.studio.page.saved"),
		Says:      p.previewOpening,
		SaysAfter: "opening",
		Save: func(ctx context.Context, draft pages.Draft) (kernel.Receipt, error) {
			receipt, err := p.Pages.Add(ctx, draft)
			if err == nil {
				leads = p.pageSlugHref(ctx, draft.ID, "?open=tiles")
			}
			return receipt, err
		},
		Close: func() {
			if leads != "" {
				p.rc.Navigate(leads)
				return
			}
			p.close()
		},
		Fields: func(model *validate.TypedForm[pages.Draft]) []widgets.FormField[pages.Draft] {
			return []widgets.FormField[pages.Draft]{
				design.TextInput(model, widgets.Field{Name: "name", Label: kit.Msg("web.studio.page.name"), Help: kit.Msg("web.studio.page.name.help"), Required: true, MaxLength: 60},
					func(d pages.Draft) string { return d.Name }, func(d *pages.Draft, v string) { d.Name = v }),
				design.TextInput(model, widgets.Field{Name: "opening", Label: kit.Msg("web.studio.page.opening"), Help: kit.Msg("web.studio.page.opening.help"), MaxLength: 200},
					func(d pages.Draft) string { return d.Opening }, func(d *pages.Draft, v string) { d.Opening = v }),
			}
		},
	})
}

func (p *page) previewOpening(ctx context.Context, draft pages.Draft) ([]design.Sentence, error) {
	if p.Pages == nil || strings.TrimSpace(draft.Opening) == "" {
		return nil, nil
	}
	opening, err := p.Pages.PreviewOpening(ctx, draft.Opening)
	if err != nil {
		return nil, err
	}
	switch opening.State {
	case pages.Ready:
		out := []design.Sentence{writtenOpening(opening.Words)}
		if len(opening.Missing) > 0 {
			out = append(out, design.Say("web.studio.figure.without", design.Word("text", withoutText(ctx, opening.Missing))))
		}
		return out, nil
	case pages.Gone:
		return []design.Sentence{design.Say("web.studio.page.opening.gone")}, nil
	case pages.Failed:
		return []design.Sentence{design.Say("web.studio.page.opening.failed")}, nil
	}
	return nil, nil
}

func writtenOpening(words []pages.Words) design.Sentence {
	parts := make([]design.Part, len(words))
	for i, piece := range words {
		switch {
		case piece.Value == nil:
			parts[i] = design.Word("", piece.Text)
		case piece.Value.Kind == pages.Month:
			parts[i] = design.Word("", design.DateText(piece.Value.Day, design.MonthName))
		default:
			parts[i] = design.Figure("", openingValueText(*piece.Value), design.Plain)
		}
	}
	return design.Written(parts...)
}

func openingValueText(value pages.Value) string {
	switch value.Kind {
	case pages.Amount:
		return design.AmountText(value.Money)
	case pages.Percent:
		return design.Percent(int(value.Hundredths))
	}
	return design.Decimal(value.Hundredths, 2)
}
