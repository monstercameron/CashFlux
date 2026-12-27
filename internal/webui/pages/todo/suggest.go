// SPDX-License-Identifier: MIT

package todo

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/stopgap"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// withSuggestions puts what the app suggests beside the list. A person who may not add to-dos
// gets none, and without any the list has the width to itself. On narrow screens, a sentinel
// below the list defers scanning for suggestions until the user scrolls near it.
func (p *todo) withSuggestions(ctx context.Context, list func(context.Context) h.Node) h.Node {
	some := func(t *rx.Track) bool {
		found, _ := p.suggested.Get(t)
		s, _ := p.data.Get(t)
		return s.CanEdit && (len(found) > 0 || p.suggested.Err(t) != nil)
	}
	waitNear := func(t *rx.Track) bool {
		return !p.wide(t) && !p.nearSuggest.Get(t)
	}
	return h.Div(
		design.BesideWhen(ctx, list, p.suggestions, some),
		h.If(waitNear, func(context.Context) h.Node {
			return h.Div(h.Aria("hidden", "true"), h.OnMount(func(ctx context.Context, el *h.ElRef) {
				near := stopgap.NearWindow(ctx, el, stopgap.NearMargin)
				rx.WatchSync(ctx, func(t *rx.Track) {
					if near(t) {
						p.nearSuggest.Set(true)
					}
				})
			}))
		}),
	)
}

// suggestions stand open where there is room beside the list and are folded below it otherwise.
func (p *todo) suggestions(ctx context.Context) h.Node {
	return h.Fragment(
		h.If(func(t *rx.Track) bool { return p.suggested.Err(t) != nil }, func(ctx context.Context) h.Node {
			return design.LoadFailed(ctx, p.suggested.Err(rx.Untracked()), p.suggested.Reload)
		}),
		h.If(func(t *rx.Track) bool { found, _ := p.suggested.Get(t); return len(found) > 0 }, func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{
				Label:  kit.Msg("web.todo.suggest"),
				OnFold: func(_ string, folded bool) { p.fewer.Set(&folded) },
				Groups: func(t *rx.Track) []design.Group {
					found, _ := p.suggested.Get(t)
					group := design.Group{ID: "suggested", Title: i18n.T(ctx, "web.todo.suggest"), Count: len(found), Folded: !p.wide(t)}
					if chosen := p.fewer.Get(t); chosen != nil {
						group.Folded = *chosen
					}
					for _, suggestion := range found {
						group.Rows = append(group.Rows, p.suggestion(ctx, suggestion))
					}
					return []design.Group{group}
				},
			})
		}),
	)
}

func (p *todo) suggestion(ctx context.Context, s tasks.Suggestion) design.Row {
	title := suggested(ctx, s)
	return design.Row{ID: s.Key, Title: title, Actions: []widgets.Action{
		{ID: "add", Label: kit.Msg("web.todo.suggest.add"), Variant: kit.Secondary, OnClick: func() {
			p.do.Run(design.RunOpts{Done: kit.Msg("web.todo.did.added"), Do: func(ctx context.Context) (kernel.Receipt, error) {
				return p.area.AcceptSuggestion(ctx, s.Key, kernel.NewID(), title)
			}})
		}},
		{ID: "later", Label: kit.Msg("web.todo.suggest.later"), Variant: kit.Ghost, OnClick: func() {
			p.do.Run(design.RunOpts{Done: kit.Msg("web.todo.suggest.hidden"), Do: func(ctx context.Context) (kernel.Receipt, error) {
				return p.area.DismissSuggestion(ctx, s.Key)
			}})
		}},
	}, ActionLabels: []kit.Text{
		kit.Msg("web.todo.suggest.add.for", i18n.Str("title", title)),
		kit.Msg("web.todo.suggest.later.for", i18n.Str("title", title)),
	}}
}

func suggested(ctx context.Context, s tasks.Suggestion) string {
	switch name := i18n.Str("name", s.Name); s.Kind {
	case tasks.ReviewWaiting:
		return plural(ctx, "web.todo.suggest.review", s.Count)
	case tasks.OverspentBudget:
		return i18n.T(ctx, "web.todo.suggest.over", name)
	default:
		return i18n.T(ctx, "web.todo.suggest.stale", name)
	}
}
