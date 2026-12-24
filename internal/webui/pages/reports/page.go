// SPDX-License-Identifier: MIT

// Package reports is the page that says where the money went, and whether that is more than before.
// page.go holds the page, look.go what its address asks for, answer.go the sentences at the top,
// flow.go the picture, chart.go, table.go and lists.go the rest of the evidence, drawer.go, line.go and basis.go what opens over it,
// words.go the phrases they share, and the copy files the wording. tax.go and taxform.go are the page
// as a help for the taxes, paper.go the version to print, files.go the tables to download, and copies.go the snapshots of earlier versions of the app.
package reports

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// report is the page while it is open.
type report struct {
	area reports.API
	rc   *router.Context
	// phone says that the screen is narrow.
	phone rx.Getter[bool]
	data  *design.Data[reports.Page]
	// line is what is behind the open line, and shown how many of its payments.
	line  *design.Data[opened]
	shown *rx.Signal[int]
	// moved says that the person went to another picture of the flow.
	moved bool
	// change saves and forgets views. remember keeps the time shown for the next visit.
	change, remember *design.Command
}

// Page returns the page on the reports area.
func Page(area reports.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		phone := observers.MatchMedia(ctx, ds.BelowMD)
		// Alternate an h.IfElse branch instead of h.Key so GoWebFrameWerks v1.23.1 does not
		// fall back and double-render reportPage's h.Fragment root (see internal/webui/mount.go).
		var (
			hasInit bool
			curView string
			parity  bool
		)
		when := func(t *rx.Track) bool {
			next := rc.Query(t, viewKey)
			if !hasInit {
				hasInit, curView = true, next
				return parity
			}
			if next != curView {
				curView = next
				parity = !parity
			}
			return parity
		}
		branch := func(ctx context.Context) h.Node {
			switch curView {
			case taxView:
				return taxPage(ctx, rc, area)
			case paperView:
				return paperPage(ctx, rc, area)
			}
			return reportPage(ctx, rc, area, phone)
		}
		return h.IfElse(when, branch, branch)
	}
}

func reportPage(ctx context.Context, rc *router.Context, area reports.API, phone rx.Getter[bool]) h.Node {
	r := &report{area: area, rc: rc, phone: phone, shown: rx.New(somePayments), change: design.NewCommand(ctx), remember: design.NewCommand(ctx)}
	r.data = design.ReadBy(ctx, r.asked, func(ctx context.Context, a asked) (reports.Page, error) { return area.Page(ctx, a.view()) })
	r.line = design.ReadBy(ctx, r.askedLine, r.readLine)
	return h.Fragment(
		design.Page(ctx, design.PageOpts{
			Title:    kit.Msg("web.reports.title"),
			Scope:    r.scope,
			MoreFn:   r.menu,
			ViewOnly: func(t *rx.Track) bool { p, ok := r.data.Get(t); return ok && !p.CanEdit },
			Opening:  func(t *rx.Track) *design.Opening { p, ok := r.data.Get(t); return opening(ctx, p, ok) },
			Body: func(ctx context.Context) h.Node {
				return design.Load(ctx, design.LoadOpts[reports.Page]{Data: r.data, Lines: 10, View: r.body})
			},
		}),
		r.drawer(ctx),
	)
}

// menu has what one needs a few times a year.
func (r *report) menu(t *rx.Track) []widgets.MenuEntry {
	p, _ := r.data.Get(t)
	to := func(id, address string) widgets.MenuEntry {
		return widgets.MenuEntry{ID: id, Label: kit.Msg("web.reports." + id), OnSelect: func() { r.rc.Navigate(address) }}
	}
	drawer := func(id, word string) widgets.MenuEntry {
		return widgets.MenuEntry{ID: id, Label: kit.Msg("web.reports." + id), OnSelect: func() { r.open(word) }}
	}
	entries := []widgets.MenuEntry{
		{ID: "full", Label: kit.Msg("web.reports.full"), OnSelect: func() { r.set(viewKey, paperView) }},
		drawer("files", openFiles), to("tax", taxAddress), to("ask", "/assistant?about=report"),
	}
	if p.Copies > 0 {
		entries = append(entries, drawer("copies", openCopies))
	}
	return entries
}

// contents says which parts there are to draw.
type contents struct{ empty, canEdit, quiet, findings bool }

// body is the evidence. A time in which nothing happened has none.
func (r *report) body(ctx context.Context, page rx.Getter[reports.Page]) h.Node {
	return h.Key(func(t *rx.Track) contents {
		p := page(t)
		return contents{empty: p.Empty, canEdit: p.CanEdit, quiet: len(p.Went.Lines)+len(p.Came.Lines) == 0, findings: len(findings(p)) > 0}
	}, func(ctx context.Context, c contents) h.Node {
		if c.empty {
			return nothingYet(ctx, c.canEdit)
		}
		var parts []func(context.Context) h.Node
		if !c.quiet {
			parts = append(parts, func(ctx context.Context) h.Node { return r.flow(ctx, page) },
				func(ctx context.Context) h.Node { return r.reasons(ctx, page, c.findings) },
				func(ctx context.Context) h.Node { return r.chart(ctx, page) })
		}
		return design.Stacked(ctx, parts...)
	})
}

// reasons are the lists: where the money went beside where it came from, where there is room.
func (r *report) reasons(ctx context.Context, page rx.Getter[reports.Page], findings bool) h.Node {
	var beside []func(context.Context) h.Node
	if findings {
		beside = append(beside, func(ctx context.Context) h.Node { return worthKnowing(ctx, page) })
	}
	beside = append(beside, func(ctx context.Context) h.Node { return r.came(ctx, page) })
	return design.Pair(ctx,
		func(ctx context.Context) h.Node { return r.went(ctx, page) },
		func(ctx context.Context) h.Node { return design.Stacked(ctx, beside...) },
	)
}

func nothingYet(ctx context.Context, canEdit bool) h.Node {
	o := widgets.EmptyOpts{Title: kit.Msg("web.reports.empty.title"), Text: kit.Msg("web.reports.empty.text"), HeadingLevel: 2}
	if canEdit {
		o.Actions = []widgets.Action{{ID: "add", Label: kit.Msg("web.reports.empty.add"), Href: transactionsPage + "?open=" + design.OpenNew}}
	}
	return design.EmptyState(ctx, o)
}
