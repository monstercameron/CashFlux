// SPDX-License-Identifier: MIT

package todo

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// withSuggestions puts what the app suggests beside the list. A person who may not add to-dos
// gets none, and without any the list has the width to itself.
func (p *todo) withSuggestions(ctx context.Context, list func(context.Context) h.Node) h.Node {
	some := func(t *rx.Track) bool {
		found, _ := p.suggested.Get(t)
		s, _ := p.data.Get(t)
		return s.CanEdit && len(found) > 0
	}
	return h.Key(some, func(ctx context.Context, some bool) h.Node {
		if !some {
			return list(ctx)
		}
		// A grid stretches what is in it, and a stack does not.
		beside := func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{p.suggestions}})
		}
		return widgets.Grid(ctx, widgets.GridOpts{Columns: 3, Gap: widgets.GapLG, Items: []widgets.GridItem{{Span: 2, Body: list}, {Body: beside}}})
	})
}

// suggestions stand open where there is room beside the list and are folded below it otherwise.
func (p *todo) suggestions(ctx context.Context) h.Node {
	wide := observers.MatchMedia(ctx, "(min-width: "+ds.Value("--fw-bp-split")+")")
	return design.Rows(ctx, design.RowsOpts{
		Label:  kit.Msg("web.todo.suggest"),
		OnFold: func(_ string, folded bool) { p.fewer.Set(&folded) },
		Groups: func(t *rx.Track) []design.Group {
			found, _ := p.suggested.Get(t)
			group := design.Group{ID: "suggested", Title: i18n.T(ctx, "web.todo.suggest"), Count: len(found), Folded: !wide(t)}
			if chosen := p.fewer.Get(t); chosen != nil {
				group.Folded = *chosen
			}
			for _, suggestion := range found {
				group.Rows = append(group.Rows, p.suggestion(ctx, suggestion))
			}
			return []design.Group{group}
		},
	})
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
