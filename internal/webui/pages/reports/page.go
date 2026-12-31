// SPDX-License-Identifier: MIT

// Package reports is the page that says where the money went, and whether that is more than before.
// page.go holds the page, look.go what its address asks for, answer.go the sentences at the top,
// flow.go the picture, chart.go, table.go and lists.go the rest of the evidence, drawer.go, line.go and basis.go what opens over it,
// words.go the phrases they share, and the copy files the wording. tax.go and taxform.go are the page
// as a help for the taxes, paper.go the version to print, files.go the tables to download, and copies.go the snapshots of earlier versions of the app.
package reports

import (
	"context"
	"errors"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/stopgap"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// askedSection identifies a deferred report section for one address and summary snapshot version.
type askedSection struct {
	asked
	version kernel.Version
	near    bool
}

// loadedSection pairs a fetched section with the exact address it was loaded for.
type loadedSection struct {
	ask  asked
	page reports.Page
	ok   bool
}

// report is the page while it is open.
type report struct {
	area reports.API
	rc   *router.Context
	// phone says that the screen is narrow.
	phone rx.Getter[bool]
	data  *design.Data[reports.Page]
	// answered says that the browser has shown the first answer.
	answered    *rx.Signal[bool]
	reasonsNear *rx.Signal[bool]
	chartNear   *rx.Signal[bool]
	reasonsData *design.Data[loadedSection]
	chartData   *design.Data[loadedSection]
	// line is what is behind the open line, and shown how many of its payments.
	line  *design.Data[opened]
	shown *rx.Signal[int]
	// moved says that the person went to another picture of the flow.
	moved bool
	// lastReasons and lastChart are the sections loaded last. They stay in place while a newer version of
	// the same address loads, or the same payments listed in another way, so that the focus and what is
	// open are not lost. For another time or other accounts only the ways to list are kept: those figures
	// must never stand under the heading of this one.
	lastReasons, lastChart loadedSection
	// change saves and forgets views. remember keeps the time shown for the next visit.
	change, remember *design.Command
}

// outerView keeps By month and Table inside the same mounted report branch so switching between
// them preserves keyboard focus, scroll position, and expanded sections.
func outerView(v string) string {
	switch v {
	case taxView, paperView:
		return v
	}
	return ""
}

// Page returns the page on the reports area.
func Page(area reports.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		phone := observers.MatchMedia(ctx, ds.BelowMD)
		root := &h.ElRef{}
		// Alternate an h.IfElse branch instead of h.Key so GoWebFrameWerks v1.23.1 does not
		// fall back and double-render reportPage's h.Fragment root (see internal/webui/mount.go).
		var (
			hasInit bool
			curView string
			parity  bool
		)
		when := func(t *rx.Track) bool {
			next := outerView(rc.Query(t, viewKey))
			if !hasInit {
				hasInit, curView = true, next
				return parity
			}
			if next != curView {
				prev := curView
				curView = next
				parity = !parity
				if (prev == paperView && next == "") || next == paperView {
					rx.AfterCommit(ctx, func() {
						if h1 := root.Find("h1"); h1 != nil && h1.IsConnected() {
							h1.Focus()
						}
					})
				}
			}
			return parity
		}
		branch := func(ctx context.Context) h.Node {
			switch curView {
			case taxView:
				return taxPage(ctx, rc, area)
			case paperView:
				return paperPage(ctx, rc, area, phone)
			}
			return reportPage(ctx, rc, area, phone)
		}
		return h.Div(h.Ref(root), h.IfElse(when, branch, branch))
	}
}

// newReport reads what the address asks for, and the line that is open over it.
func newReport(ctx context.Context, rc *router.Context, area reports.API, phone rx.Getter[bool]) *report {
	r := &report{
		area: area, rc: rc, phone: phone, shown: rx.New(somePayments),
		answered: rx.New(false), reasonsNear: rx.New(false), chartNear: rx.New(false),
		change: design.NewCommand(ctx), remember: design.NewCommand(ctx),
	}
	r.data = design.ReadBy(ctx, r.asked, func(ctx context.Context, a asked) (reports.Page, error) { return area.Summary(ctx, a.view()) })
	r.reasonsData = r.readSection(ctx, reports.SectionReasons, r.reasonsNear)
	r.chartData = r.readSection(ctx, reports.SectionChart, r.chartNear)
	r.line = design.ReadBy(ctx, r.askedLine, r.readLine)
	return r
}

func reportPage(ctx context.Context, rc *router.Context, area reports.API, phone rx.Getter[bool]) h.Node {
	r := newReport(ctx, rc, area, phone)
	// The answer, its links and what needs attention each ask for the opening, also when only the address
	// changes. It is put into words once for every report.
	first := rx.NewMemo(ctx, func(t *rx.Track) *design.Opening {
		p, ok := r.data.Get(t)
		return opening(ctx, p, ok, r.asked(t).sameFilters())
	})
	return h.Fragment(
		design.Page(ctx, design.PageOpts{
			Title:    kit.Msg("web.reports.title"),
			Scope:    r.scope,
			MoreFn:   r.menu,
			ViewOnly: func(t *rx.Track) bool { p, ok := r.data.Get(t); return ok && !p.CanEdit },
			Opening:  first.Get,
			Body: func(ctx context.Context) h.Node {
				return design.Load(ctx, design.LoadOpts[reports.Page]{Data: r.data, Lines: bodyLines, View: r.body})
			},
		}),
		r.drawer(ctx),
	)
}

func (r *report) readSection(ctx context.Context, section reports.Section, near *rx.Signal[bool]) *design.Data[loadedSection] {
	return design.ReadBy(ctx, func(t *rx.Track) askedSection {
		sum, ok := r.data.Get(t)
		if !ok || sum.Empty || sum.Version == 0 || !near.Get(t) {
			return askedSection{}
		}
		return askedSection{asked: r.asked(t), version: sum.Version, near: true}
	}, func(ctx context.Context, a askedSection) (loadedSection, error) {
		if !a.near || a.version == 0 {
			return loadedSection{}, nil
		}
		part, err := r.area.Section(ctx, a.view(), a.version, section)
		if errors.Is(err, kernel.ErrStale) {
			// Data changed between summary and this section: reload summary so sections never disagree.
			r.data.Reload()
			return loadedSection{}, err
		}
		if err != nil {
			return loadedSection{}, err
		}
		return loadedSection{ask: a.asked, page: part, ok: true}, nil
	})
}

func (r *report) sectionReady(data *design.Data[loadedSection], t *rx.Track) (reports.Page, bool) {
	base, hasBase := r.data.Get(t)
	if !hasBase {
		return reports.Page{}, false
	}
	// A complete static page returned with Version == 0 (such as test fakes) needs no section fetch.
	if base.Version == 0 {
		return base, true
	}
	sec, hasSec := data.Get(t)
	if !hasSec || !sec.ok || sec.ask != r.asked(t) || sec.page.Version != base.Version {
		return reports.Page{}, false
	}
	return sec.page, true
}

// samePayments says that two addresses add up the same payments, and only list them in another way.
func (a asked) samePayments(b asked) bool {
	a.by, a.sort, b.by, b.sort = "", "", "", ""
	return a == b
}

// section returns a section for the address that is open. While a newer version of it loads, or the same
// payments in another order or by something else, that is the one loaded last: the page would lose half
// its height for a moment, and what was just pressed would jump. last keeps it.
func (r *report) section(data *design.Data[loadedSection], last *loadedSection, t *rx.Track) (reports.Page, bool) {
	ask := r.asked(t)
	if part, ok := r.sectionReady(data, t); ok {
		*last = loadedSection{ask: ask, page: part, ok: true}
		return part, true
	}
	if last.ok && last.ask.samePayments(ask) {
		return last.page, true
	}
	return reports.Page{}, false
}

// merged lays the sections that are loaded over the summary.
func (r *report) merged(t *rx.Track) reports.Page {
	base, _ := r.data.Get(t)
	if part, ok := r.section(r.reasonsData, &r.lastReasons, t); ok {
		base.Went, base.Came, base.Findings = part.Went, part.Came, part.Findings
	}
	if part, ok := r.section(r.chartData, &r.lastChart, t); ok {
		base.Steps, base.StepKind, base.KeptIn, base.Finished, base.Rhythm = part.Steps, part.StepKind, part.KeptIn, part.Finished, part.Rhythm
	}
	return base
}

func (r *report) reasonsReady(t *rx.Track) bool {
	_, ok := r.section(r.reasonsData, &r.lastReasons, t)
	return ok
}

// listedBy is how the lines in sight are listed, which is the way before while those of another way load.
func (r *report) listedBy(t *rx.Track, ways []reports.Way) reports.By {
	if r.reasonsReady(t) && r.lastReasons.ok {
		return oneOf(ways, reports.By(r.lastReasons.ask.by))
	}
	return byIn(t, r, ways)
}

// reasonsLoaded keeps the reasons and their controls in place once they were there, also while those of
// another address load. The lists in them wait for reasonsReady.
func (r *report) reasonsLoaded(t *rx.Track) bool { return r.reasonsReady(t) || r.lastReasons.ok }

func (r *report) reasonsPage(t *rx.Track) reports.Page {
	out := r.merged(t)
	if !r.reasonsReady(t) && r.lastReasons.ok {
		out.Ways, out.Before = r.lastReasons.page.Ways, r.lastReasons.page.Before
	}
	return out
}

func (r *report) chartReady(t *rx.Track) bool {
	_, ok := r.section(r.chartData, &r.lastChart, t)
	return ok
}

// bodyLines is how many lines stand in for what is below the answer.
const bodyLines = 10

// afterAnswer draws the evidence once the browser has shown the answer above it. Until then the lines
// that stood there while the report loaded stay in place. Another report replaces the one in sight at once.
func (r *report) afterAnswer(ctx context.Context, draw func(context.Context) h.Node) h.Node {
	if !r.answered.Peek() {
		stopgap.AfterFirstPaint(ctx, func() { r.answered.Set(true) })
	}
	return h.IfElse(r.answered.Get, draw, func(ctx context.Context) h.Node {
		return widgets.Skeleton(ctx, widgets.SkeletonOpts{Lines: bodyLines})
	})
}

func nearSlot(ready rx.Getter[bool], onNear func(), lines int, draw func(context.Context) h.Node) h.Node {
	return h.Div(
		h.OnMount(func(ctx context.Context, el *h.ElRef) {
			near := stopgap.NearWindow(ctx, el, stopgap.NearMargin)
			rx.WatchSync(ctx, func(t *rx.Track) {
				if near(t) {
					onNear()
				}
			})
		}),
		h.IfElse(ready, draw, func(ctx context.Context) h.Node {
			return widgets.Skeleton(ctx, widgets.SkeletonOpts{Lines: lines})
		}),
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
		{ID: "full", Label: kit.Msg("web.reports.full"), OnSelect: func() { design.SetWord(r.rc, viewKey, paperView) }},
		drawer("files", openFiles), to("tax", taxAddress), to("ask", "/assistant?about=report"),
	}
	if p.Copies > 0 {
		entries = append(entries, drawer("copies", openCopies))
	}
	return entries
}

// contents says which parts there are to draw.
type contents struct{ empty, canEdit, quiet bool }

// body draws the flow from Summary right after the answer, and defers Reasons and Chart until they
// come near the viewport, keeping every section pinned to the same dataset version.
func (r *report) body(ctx context.Context, page rx.Getter[reports.Page]) h.Node {
	return h.Key(func(t *rx.Track) contents {
		p := page(t)
		quiet := p.Flow == nil && len(p.Went.Lines)+len(p.Came.Lines) == 0 && p.In.Amount.IsZero() && p.Out.Amount.IsZero() && len(p.In.Missing) == 0 && len(p.Out.Missing) == 0
		return contents{empty: p.Empty, canEdit: p.CanEdit, quiet: quiet}
	}, func(ctx context.Context, c contents) h.Node {
		if c.empty {
			return nothingYet(ctx, c.canEdit)
		}
		if c.quiet {
			return design.Stacked(ctx)
		}
		parts := []func(context.Context) h.Node{
			func(ctx context.Context) h.Node { return r.flow(ctx, page) },
			func(ctx context.Context) h.Node {
				return nearSlot(r.reasonsLoaded, func() { r.reasonsNear.Set(true) }, 6, func(ctx context.Context) h.Node {
					return r.reasons(ctx, r.reasonsPage)
				})
			},
			func(ctx context.Context) h.Node {
				return nearSlot(r.chartReady, func() { r.chartNear.Set(true) }, 8, func(ctx context.Context) h.Node {
					return r.chart(ctx, r.merged)
				})
			},
		}
		return r.afterAnswer(ctx, func(ctx context.Context) h.Node { return design.Stacked(ctx, parts...) })
	})
}

// reasons are the lists: where the money went beside where it came from, where there is room.
func (r *report) reasons(ctx context.Context, page rx.Getter[reports.Page]) h.Node {
	beside := []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return len(findings(page(t))) > 0 }, func(ctx context.Context) h.Node {
				return worthKnowing(ctx, page)
			})
		},
		func(ctx context.Context) h.Node { return r.came(ctx, page) },
	}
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
