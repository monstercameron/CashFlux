// SPDX-License-Identifier: MIT

// Package health is the page that judges how sound the finances are. page.go holds the page,
// answer.go the sentence at the top, dial.go the score taken apart, factors.go and shocks.go the lists
// below it, drawer.go what opens over them, parts.go and evidence.go what each thing the score is made of has to say, and copy.go
// the wording.
//
// It only judges. What to do first is on Fix my finances.
package health

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Page returns the page on the health area. The page and its drawer read the same answer, so they
// cannot disagree.
func Page(area health.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		data := design.Read(ctx, area.Page)
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Title:    kit.Msg("web.health.title"),
				ViewOnly: func(t *rx.Track) bool { p, ok := data.Get(t); return ok && !p.CanEdit },
				Opening:  func(t *rx.Track) *design.Opening { p, ok := data.Get(t); return opening(ctx, p, ok) },
				Body: func(ctx context.Context) h.Node {
					return design.Load(ctx, design.LoadOpts[health.Page]{Data: data, Lines: 8, View: body})
				},
			}),
			drawer(ctx, rc, data),
		)
	}
}

// contents says which parts there are to draw.
type contents struct{ empty, canEdit, scored, shocks bool }

func body(ctx context.Context, page rx.Getter[health.Page]) h.Node {
	return h.Key(func(t *rx.Track) contents {
		p := page(t)
		return contents{empty: p.Empty, canEdit: p.CanEdit, scored: p.Score != nil, shocks: len(p.Shocks) > 0}
	}, func(ctx context.Context, c contents) h.Node {
		if c.empty {
			return nothingYet(ctx, c.canEdit)
		}
		pointed := rx.New("")
		var items []func(context.Context) h.Node
		if c.scored {
			items = append(items, newDial(page, pointed).draw)
		}
		lists := func(ctx context.Context) h.Node { return factors(ctx, page, pointed) }
		if c.shocks {
			lists = func(ctx context.Context) h.Node {
				return widgets.Stack(ctx, widgets.StackOpts{Grid: true, Responsive: widgets.ResponsiveColumns{Base: 1, MD: 1, LG: 2}, Items: []func(context.Context) h.Node{
					func(ctx context.Context) h.Node { return factors(ctx, page, pointed) },
					func(ctx context.Context) h.Node { return shocks(ctx, page) },
				}})
			}
		}
		return widgets.Stack(ctx, widgets.StackOpts{Items: append(items, lists)})
	})
}

func nothingYet(ctx context.Context, canEdit bool) h.Node {
	o := widgets.EmptyOpts{Title: kit.Msg("web.health.empty.title"), Text: kit.Msg("web.health.empty.text"), HeadingLevel: 2}
	if canEdit {
		o.Actions = []widgets.Action{{ID: "add", Label: kit.Msg("web.health.empty.add"), Href: "/accounts?open=" + design.OpenNew}}
	}
	return widgets.EmptyState(ctx, o)
}
