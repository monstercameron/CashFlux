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

// suggestionsPending reports that suggestions are still on their way for the wide two-column list,
// so the side column keeps its place with skeleton lines instead of narrowing the list on arrival.
func (p *todo) suggestionsPending(t *rx.Track) bool {
	if !p.wide(t) {
		return false
	}
	s, ok := p.data.Get(t)
	if !ok || !s.CanEdit || s.look.layout != tasks.List {
		return false
	}
	if p.suggested.Err(t) != nil {
		return false
	}
	got, ready := p.suggested.Get(t)
	return !ready || !got.loaded
}

// withSuggestions puts what the app suggests beside the list. A person who may not add to-dos
// gets none, and without any the list has the width to itself. On wide windows the column keeps
// its place while suggestions are on their way; on narrow screens a sentinel below the list defers
// scanning until the user scrolls near it.
func (p *todo) withSuggestions(ctx context.Context, list func(context.Context) h.Node) h.Node {
	some := func(t *rx.Track) bool {
		s, _ := p.data.Get(t)
		if !s.CanEdit {
			return false
		}
		got, _ := p.suggested.Get(t)
		return p.suggestionsPending(t) || len(got.items) > 0 || p.suggested.Err(t) != nil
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
		h.If(p.suggestionsPending, func(ctx context.Context) h.Node {
			return widgets.Skeleton(ctx, widgets.SkeletonOpts{Lines: 4})
		}),
		h.If(func(t *rx.Track) bool { got, _ := p.suggested.Get(t); return len(got.items) > 0 }, func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{
				Label:  kit.Msg("web.todo.suggest"),
				OnFold: func(_ string, folded bool) { p.fewer.Set(&folded) },
				Groups: func(t *rx.Track) []design.Group {
					got, _ := p.suggested.Get(t)
					group := design.Group{ID: "suggested", Title: i18n.T(ctx, "web.todo.suggest"), Count: len(got.items), Folded: !p.wide(t)}
					if chosen := p.fewer.Get(t); chosen != nil {
						group.Folded = *chosen
					}
					for _, suggestion := range got.items {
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
		kit.Msg("web.todo.suggest.add.for", design.Named("title", title)),
		kit.Msg("web.todo.suggest.later.for", design.Named("title", title)),
	}}
}

func suggested(ctx context.Context, s tasks.Suggestion) string {
	switch name := design.Named("name", s.Name); s.Kind {
	case tasks.ReviewWaiting:
		return design.Plural(ctx, "web.todo.suggest.review", s.Count)
	case tasks.OverspentBudget:
		return i18n.T(ctx, "web.todo.suggest.over", name)
	default:
		return i18n.T(ctx, "web.todo.suggest.stale", name)
	}
}
