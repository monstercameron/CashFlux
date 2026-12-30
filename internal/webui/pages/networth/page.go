// SPDX-License-Identifier: MIT

// Package networth is the page that says what the household is worth and why that changed. page.go
// holds the page, look.go and stretch.go what its address asks for, answer.go the sentence at the top, chart.go,
// changes.go, sides.go and milestones.go the evidence, drawer.go what opens over it, and copy.go the
// wording.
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
	// part is the change in the stretch somebody chose, nil when none is.
	part *design.Data[*networth.Change]
	// remember keeps the time shown for the next visit.
	remember *design.Command
}

// Page returns the page on the net worth area.
func Page(area networth.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		w := &worth{area: area, rc: rc, remember: design.NewCommand(ctx)}
		w.data = design.ReadBy(ctx, w.asks, w.read(ctx))
		w.part = design.ReadBy(ctx, w.askedDays, w.explain(ctx))
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Title:    kit.Msg("web.networth.title"),
				Scope:    w.scope,
				ViewOnly: func(t *rx.Track) bool { page, ok := w.data.Get(t); return ok && !page.CanEdit },
				Opening: func(t *rx.Track) *design.Opening {
					page, ok := w.data.Get(t)
					return opening(ctx, page, w.member(t), ok)
				},
				Body: func(ctx context.Context) h.Node {
					return design.Load(ctx, design.LoadOpts[networth.Page]{Data: w.data, Lines: 8, View: w.body})
				},
			}),
			w.drawer(ctx),
		)
	}
}

// read returns the query for what the address asks. When it does not say how many months, it is the number
// of the last visit.
func (w *worth) read(words context.Context) func(context.Context, asked) (networth.Page, error) {
	return func(ctx context.Context, asked asked) (networth.Page, error) {
		months := asked.months
		if months == unsaid {
			choice, err := w.area.Choice(ctx)
			if err != nil {
				return networth.Page{}, err
			}
			months = choice.Months
		}
		return w.area.Page(ctx, networth.View{Months: months, MemberID: asked.member, Adjustment: i18n.T(words, "web.networth.adjustment")})
	}
}

// contents says which parts there are to draw.
type contents struct {
	empty, canEdit, counted bool
	// member is the name of the member of the view, and memberID what the address says.
	member, memberID string
}

// body is the evidence. Without an account that counts there is none, and the answer says why.
func (w *worth) body(ctx context.Context, page rx.Getter[networth.Page]) h.Node {
	return h.Key(func(t *rx.Track) contents {
		p := page(t)
		return contents{empty: p.Empty, canEdit: p.CanEdit, counted: p.Counted > 0, member: p.Member, memberID: w.member(t)}
	}, func(ctx context.Context, c contents) h.Node {
		switch {
		case c.empty && c.member != "":
			return w.nothingOf(ctx, c.member)
		case c.empty:
			return nothingYet(ctx, c.canEdit)
		case !c.counted:
			return h.Fragment()
		}
		return design.Stacked(ctx,
			func(ctx context.Context) h.Node { return w.history(ctx, page) },
			func(ctx context.Context) h.Node { return w.changes(ctx, page) },
			func(ctx context.Context) h.Node { return w.sides(ctx, page) },
			func(ctx context.Context) h.Node { return milestones(ctx, page) },
		)
	})
}

// sides puts the two sides of the balance sheet beside the accounts that moved.
func (w *worth) sides(ctx context.Context, page rx.Getter[networth.Page]) h.Node {
	return design.Beside(ctx,
		func(ctx context.Context) h.Node { return h.Fragment(w.own(ctx, page), w.owe(ctx, page)) },
		func(ctx context.Context) h.Node { return w.movers(ctx, page) })
}

// nothingOf is for a member who has no account while others have.
func (w *worth) nothingOf(ctx context.Context, member string) h.Node {
	return design.EmptyState(ctx, widgets.EmptyOpts{
		Title: kit.Msg("web.networth.empty.member", design.Named("member", member)), HeadingLevel: 2,
		Actions: []widgets.Action{{ID: "everyone", Label: kit.Msg("web.networth.everyone"), Variant: kit.Secondary, OnClick: func() { design.SetWord(w.rc, design.MemberKey, "") }}},
	})
}

func nothingYet(ctx context.Context, canEdit bool) h.Node {
	o := widgets.EmptyOpts{Title: kit.Msg("web.networth.empty.title"), Text: kit.Msg("web.networth.empty.text"), HeadingLevel: 2}
	if canEdit {
		o.Actions = []widgets.Action{{ID: "add", Label: kit.Msg("web.networth.empty.add"), Href: "/accounts?open=" + design.OpenNew}}
	}
	return design.EmptyState(ctx, o)
}
