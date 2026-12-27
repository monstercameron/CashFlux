// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// reaches lists up to which day the files of each account go. For one account the answer says it.
func (l *list) reaches(ctx context.Context, page rx.Getter[documents.Page]) h.Node {
	return h.If(func(t *rx.Track) bool { return len(page(t).Reaches) > 1 }, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{
			Label: kit.Msg("web.documents.reaches"), Title: kit.Msg("web.documents.reaches"),
			Rows: func(t *rx.Track) []design.Row { return l.reachRows(ctx, page(t)) },
		})
	})
}

func (l *list) reachRows(ctx context.Context, page documents.Page) []design.Row {
	out := make([]design.Row, len(page.Reaches))
	for i, reach := range page.Reaches {
		out[i] = design.Row{
			ID: reach.AccountID, Title: reach.Account, Href: "?" + accountKey + "=" + url.QueryEscape(reach.AccountID),
			Reading: i18n.T(ctx, "web.documents.reaches.to", i18n.Str("day", design.Day(ctx, reach.Through, page.Today))),
		}
		if !reach.Behind {
			continue
		}
		out[i].Tone = design.Watch
		if page.CanEdit {
			out[i].Actions = []widgets.Action{{ID: "add", Label: kit.Msg("web.documents.new"), Variant: kit.Ghost, OnClick: func() {
				l.open(design.OpenKey, design.OpenNew, accountKey, reach.AccountID)
			}}}
		}
	}
	return out
}

// search finds imports by name, account and, when the household has more than one, the kind of file.
func (l *list) search(ctx context.Context, page rx.Getter[documents.Page]) h.Node {
	return h.Key(func(t *rx.Track) bool { return len(page(t).Kinds) > 1 }, func(ctx context.Context, kinds bool) h.Node {
		filters := []design.Filter{{ID: accountKey, Label: kit.Msg("web.documents.for"), Options: func(t *rx.Track) []kit.Option {
			return append([]kit.Option{{Label: kit.Msg("web.documents.anyAccount")}}, choices(page(t).Accounts)...)
		}}}
		if kinds {
			filters = append(filters, kindFilter(ctx, page))
		}
		return design.Filters(ctx, l.rc, design.FiltersOpts{
			Search: kit.Msg("web.documents.find"), Filters: filters,
			Matches: func(t *rx.Track) string {
				n := page(t).DoneCount + len(page(t).Open)
				return i18n.Plural(ctx, "web.documents.matches", float64(n), design.Count("count", n))
			},
		})
	})
}

func kindFilter(ctx context.Context, page rx.Getter[documents.Page]) design.Filter {
	return design.Filter{ID: kindKey, Label: kit.Msg("web.documents.kind"), Options: func(t *rx.Track) []kit.Option {
		options := []kit.Option{{Label: kit.Msg("web.documents.anyKind")}}
		for _, kind := range page(t).Kinds {
			options = append(options, kit.Option{Value: string(kind), Label: kit.Lit(kindName(ctx, kind))})
		}
		return options
	}}
}
