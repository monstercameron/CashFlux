// SPDX-License-Identifier: MIT

// Package networth is the page that says what the household is worth and why that changed. page.go
// holds the page, look.go what its address asks for, answer.go the sentence at the top, changes.go,
// sides.go and milestones.go the evidence, and copy.go the wording.
package networth

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// worth is the page while it is open.
type worth struct {
	area networth.API
	rc   *router.Context
	data *design.Data[networth.Page]
	// remember keeps the time shown for the next visit.
	remember *design.Command
}

// Page returns the page on the net worth area.
func Page(area networth.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		w := &worth{area: area, rc: rc, remember: design.NewCommand(ctx)}
		w.data = design.ReadBy(ctx, askedMonths(rc), w.read(ctx))
		return design.Page(ctx, design.PageOpts{
			Title:    kit.Msg("web.networth.title"),
			Scope:    w.scope,
			ViewOnly: func(t *rx.Track) bool { page, ok := w.data.Get(t); return ok && !page.CanEdit },
			Opening:  func(t *rx.Track) *design.Opening { page, ok := w.data.Get(t); return opening(ctx, page, ok) },
			Body: func(ctx context.Context) h.Node {
				return design.Load(ctx, design.LoadOpts[networth.Page]{Data: w.data, Lines: 8, View: w.body})
			},
		})
	}
}

// read returns the query for a number of months. When the address does not say, it is the number of
// the last visit.
func (w *worth) read(words context.Context) func(context.Context, int) (networth.Page, error) {
	return func(ctx context.Context, months int) (networth.Page, error) {
		if months == unsaid {
			choice, err := w.area.Choice(ctx)
			if err != nil {
				return networth.Page{}, err
			}
			months = choice.Months
		}
		return w.area.Page(ctx, networth.View{Months: months, Adjustment: i18n.T(words, "web.networth.adjustment")})
	}
}

// contents says which parts there are to draw.
type contents struct{ empty, canEdit, counted bool }

// body is the evidence. Without an account that counts there is none, and the answer says why.
func (w *worth) body(ctx context.Context, page rx.Getter[networth.Page]) h.Node {
	return h.Key(func(t *rx.Track) contents {
		p := page(t)
		return contents{empty: p.Empty, canEdit: p.CanEdit, counted: p.Counted > 0}
	}, func(ctx context.Context, c contents) h.Node {
		switch {
		case c.empty:
			return nothingYet(ctx, c.canEdit)
		case !c.counted:
			return leftOut(page)
		}
		return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node { return w.reasons(ctx, page) },
			func(ctx context.Context) h.Node { return milestones(ctx, page) },
			func(context.Context) h.Node { return leftOut(page) },
		}})
	})
}

// reasons stand beside the two sides of the balance sheet where there is room.
func (w *worth) reasons(ctx context.Context, page rx.Getter[networth.Page]) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Grid: true, Responsive: widgets.ResponsiveColumns{Base: 1, MD: 1, LG: 2}, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node { return w.changes(ctx, page) },
		func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
				func(ctx context.Context) h.Node { return own(ctx, page) },
				func(ctx context.Context) h.Node { return owe(ctx, page) },
			}})
		},
	}})
}

func nothingYet(ctx context.Context, canEdit bool) h.Node {
	o := widgets.EmptyOpts{Title: kit.Msg("web.networth.empty.title"), Text: kit.Msg("web.networth.empty.text"), HeadingLevel: 2}
	if canEdit {
		o.Actions = []widgets.Action{{ID: "add", Label: kit.Msg("web.networth.empty.add"), Href: "/accounts?open=" + design.OpenNew}}
	}
	return widgets.EmptyState(ctx, o)
}
