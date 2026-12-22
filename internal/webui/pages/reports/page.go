// SPDX-License-Identifier: MIT

// Package reports is the page that says where the money went, and whether that is more than before.
// page.go holds the page, look.go what its address asks for, answer.go the sentences at the top,
// chart.go, table.go and lists.go the evidence, drawer.go, line.go and basis.go what opens over it,
// words.go the phrases they share, and the copy files the wording.
package reports

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// report is the page while it is open.
type report struct {
	area reports.API
	rc   *router.Context
	data *design.Data[reports.Page]
	// line is what is behind the open line, and shown how many of its payments.
	line  *design.Data[opened]
	shown *rx.Signal[int]
	// change saves and forgets views. remember keeps the time shown for the next visit.
	change, remember *design.Command
}

// Page returns the page on the reports area.
func Page(area reports.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		r := &report{area: area, rc: rc, shown: rx.New(somePayments), change: design.NewCommand(ctx), remember: design.NewCommand(ctx)}
		r.data = design.ReadBy(ctx, r.asked, func(ctx context.Context, a asked) (reports.Page, error) { return area.Page(ctx, a.view()) })
		r.line = design.ReadBy(ctx, r.askedLine, r.readLine)
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Title:    kit.Msg("web.reports.title"),
				Scope:    r.scope,
				ViewOnly: func(t *rx.Track) bool { p, ok := r.data.Get(t); return ok && !p.CanEdit },
				Opening:  func(t *rx.Track) *design.Opening { p, ok := r.data.Get(t); return opening(ctx, p, ok) },
				Body: func(ctx context.Context) h.Node {
					return design.Load(ctx, design.LoadOpts[reports.Page]{Data: r.data, Lines: 10, View: r.body})
				},
			}),
			r.drawer(ctx),
		)
	}
}

// contents says which parts there are to draw.
type contents struct{ empty, canEdit, quiet, findings bool }

// body is the evidence. A time in which nothing happened has none, but keeps its filters.
func (r *report) body(ctx context.Context, page rx.Getter[reports.Page]) h.Node {
	return h.Key(func(t *rx.Track) contents {
		p := page(t)
		return contents{empty: p.Empty, canEdit: p.CanEdit, quiet: len(p.Went.Lines)+len(p.Came.Lines) == 0, findings: len(p.Findings) > 0}
	}, func(ctx context.Context, c contents) h.Node {
		if c.empty {
			return nothingYet(ctx, c.canEdit)
		}
		parts := []func(context.Context) h.Node{func(ctx context.Context) h.Node { return r.filters(ctx, page) }}
		if !c.quiet {
			parts = append(parts, func(ctx context.Context) h.Node { return r.chart(ctx, page) },
				func(ctx context.Context) h.Node { return r.reasons(ctx, page, c.findings) })
		}
		return widgets.Stack(ctx, widgets.StackOpts{Items: parts})
	})
}

// reasons are the lists: where the money went beside where it came from, where there is room.
func (r *report) reasons(ctx context.Context, page rx.Getter[reports.Page], findings bool) h.Node {
	beside := []func(context.Context) h.Node{func(ctx context.Context) h.Node { return came(ctx, page) }}
	if findings {
		beside = append(beside, func(ctx context.Context) h.Node { return worthKnowing(ctx, page) })
	}
	return widgets.Stack(ctx, widgets.StackOpts{Grid: true, Responsive: widgets.ResponsiveColumns{Base: 1, MD: 1, LG: 2}, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node { return r.went(ctx, page) },
		func(ctx context.Context) h.Node { return widgets.Stack(ctx, widgets.StackOpts{Items: beside}) },
	}})
}

func nothingYet(ctx context.Context, canEdit bool) h.Node {
	o := widgets.EmptyOpts{Title: kit.Msg("web.reports.empty.title"), Text: kit.Msg("web.reports.empty.text"), HeadingLevel: 2}
	if canEdit {
		o.Actions = []widgets.Action{{ID: "add", Label: kit.Msg("web.reports.empty.add"), Href: transactionsPage + "?open=" + design.OpenNew}}
	}
	return widgets.EmptyState(ctx, o)
}
