// SPDX-License-Identifier: MIT

package categories

import (
	"context"
	"net/url"
	"unicode/utf8"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// lists are the search, the order and the two lists.
func (p *page) lists(ctx context.Context, now rx.Getter[categories.Page]) h.Node {
	nothing := func(t *rx.Track) bool { return p.loadedSearch.Get(t) != "" && now(t).Matching == 0 }
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Row: true, Gap: widgets.GapSM, AlignItems: widgets.AlignItemsEnd, Items: []func(context.Context) h.Node{
				func(ctx context.Context) h.Node {
					return design.Filters(ctx, p.rc, design.FiltersOpts{Search: kit.Msg("web.categories.search"), KeepSearch: true})
				},
				p.order,
			}})
		},
		func(context.Context) h.Node {
			return h.IfElse(nothing, p.noMatch, func(ctx context.Context) h.Node { return h.Div(h.Ref(p.listRef), p.sides(ctx, now)) })
		},
	}})
}

const maxEchoQueryRunes = 60

// shortQuery clamps long unbroken search terms echoed in the empty-search heading so they never
// stretch the page horizontally on phone or desktop.
func shortQuery(q string) string {
	if utf8.RuneCountInString(q) <= maxEchoQueryRunes {
		return q
	}
	r := []rune(q)
	return string(r[:maxEchoQueryRunes]) + "…"
}

func (p *page) noMatch(ctx context.Context) h.Node {
	return design.NothingFound(ctx, widgets.EmptyOpts{
		Compact: true, HeadingLevel: 2,
		Title: kit.Fn(func(t *rx.Track) string {
			return i18n.T(ctx, "web.categories.none.title", design.Named("q", shortQuery(p.loadedSearch.Get(t))))
		}),
		Actions: []widgets.Action{{ID: "clear", Label: kit.Msg("web.categories.none.clear"), Variant: kit.Secondary, OnClick: func() { design.ClearFilters(p.rc, nil) }}},
	})
}

var orderNames = map[categories.By]string{categories.ByAmount: "web.categories.by.amount", categories.ByName: "web.categories.by.name"}

// order is the menu with the order of the lists. Its name is the one in use. On a phone its entries
// are in the menu of the page, so that the search has the whole line.
func (p *page) order(context.Context) h.Node {
	return h.If(func(t *rx.Track) bool { return !p.phone(t) }, func(ctx context.Context) h.Node {
		language := design.Tongue(ctx)
		return design.Menu(ctx, widgets.MenuOpts{
			Common: kit.Common{ID: "order"}, Variant: kit.Outline, Items: p.orders(), Placement: a11y.BottomEnd,
			Label: kit.Fn(func(t *rx.Track) string { language(t); return i18n.T(ctx, orderNames[viewAt(p.rc)(t).By]) }),
		})
	})
}

// orders are the entries of that menu.
func (p *page) orders() []widgets.MenuEntry {
	entry := func(id string, order categories.By) widgets.MenuEntry {
		return widgets.MenuEntry{
			ID: id, Label: kit.Msg(orderNames[order]), Radio: true, Checked: func(t *rx.Track) bool { return viewAt(p.rc)(t).By == order },
			OnSelect: func() {
				p.rewrite(func(words url.Values) {
					words.Del(byKey)
					if order != categories.ByAmount {
						words.Set(byKey, string(order))
					}
				})
			},
		}
	}
	return []widgets.MenuEntry{entry("amount", categories.ByAmount), entry("name", categories.ByName)}
}
