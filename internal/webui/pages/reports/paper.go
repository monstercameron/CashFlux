// SPDX-License-Identifier: MIT

package reports

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// paperView is the word of the address for the whole report in one column, made to be printed.
const paperView = "full"

// opus is the whole report: the page and everything that is behind a press on the screen.
type opus struct {
	page reports.Page
	full reports.Full
}

// paperPage has the same answer and the same figures as the page, with every list open.
func paperPage(ctx context.Context, rc *router.Context, area reports.API) h.Node {
	r := &report{area: area, rc: rc}
	data := design.ReadBy(ctx, r.asked, func(ctx context.Context, a asked) (opus, error) {
		page, err := area.Page(ctx, a.view())
		if err != nil || page.Empty {
			return opus{page: page}, err
		}
		full, err := area.Full(ctx, a.view())
		return opus{page, full}, err
	})
	return design.Page(ctx, design.PageOpts{
		Title: kit.Msg("web.reports.full"),
		Main:  &widgets.Action{ID: "print", Label: kit.Msg("web.reports.print"), OnClick: func() { app.Go(ctx, func(ctx context.Context) { _ = design.Print(ctx) }) }},
		Opening: func(t *rx.Track) *design.Opening {
			now, ok := data.Get(t)
			if !ok || now.page.Empty {
				return nil
			}
			return &design.Opening{Answer: answer(ctx, now.page), Links: []widgets.Action{{ID: "back", Label: kit.Msg("web.reports.back"), OnClick: func() { r.set(viewKey, "") }}}}
		},
		Body: func(ctx context.Context) h.Node {
			return design.Load(ctx, design.LoadOpts[opus]{Data: data, Lines: 20, View: r.paper})
		},
	})
}

// paper is one column of panels. A time without a transaction has none.
func (r *report) paper(ctx context.Context, now rx.Getter[opus]) h.Node {
	page := func(t *rx.Track) reports.Page { return now(t).page }
	return h.Key(func(t *rx.Track) int { return len(now(t).full.Lists) }, func(ctx context.Context, lists int) h.Node {
		if page(rx.Untracked()).Empty {
			return nothingYet(ctx, page(rx.Untracked()).CanEdit)
		}
		panel := func(id string, title kit.Text, body func(context.Context) h.Node) func(context.Context) h.Node {
			return func(ctx context.Context) h.Node {
				return widgets.Panel(ctx, widgets.PanelOpts{Common: kit.Common{ID: id}, Title: title, HeadingLevel: 2, Body: body})
			}
		}
		list := func(id string, title kit.Text, by func(*rx.Track) reports.By, of func(*rx.Track) reports.List) func(context.Context) h.Node {
			return func(ctx context.Context) h.Node {
				return widgets.Panel(ctx, widgets.PanelOpts{
					Common: kit.Common{ID: id}, Title: title, HeadingLevel: 2, Subtitle: kit.Fn(func(t *rx.Track) string { return inAll(ctx, of(t).Total) }),
					Body: func(ctx context.Context) h.Node {
						return design.Rows(ctx, design.RowsOpts{Label: title, Plain: true, Rows: func(t *rx.Track) []design.Row { return lineRows(ctx, page(t), of(t), by(t)) }})
					},
				})
			}
		}
		parts := []func(context.Context) h.Node{
			panel("sum", kit.Msg("web.reports.inOut"), func(ctx context.Context) h.Node { return balance(ctx, page) }),
			panel("table", kit.Msg("web.reports.table"), func(ctx context.Context) h.Node {
				return r.matrix(ctx, func(t *rx.Track) reports.Table { return now(t).full.Table })
			}),
			list("went", kit.Msg("web.reports.went"), func(t *rx.Track) reports.By { return reports.By(r.rc.Query(t, byKey)) }, func(t *rx.Track) reports.List { return page(t).Went }),
			list("came", kit.Msg("web.reports.came"), rx.Const(reports.ByCategory), func(t *rx.Track) reports.List { return page(t).Came }),
		}
		for i := range lists {
			way := now(rx.Untracked()).full.Lists[i].Way
			title := kit.Lit(way.Name)
			if way.Name == "" {
				title = kit.Msg("web.reports.paper." + wayKey(way.By))
			}
			parts = append(parts, list("list-"+string(way.By), title, rx.Const(way.By), func(t *rx.Track) reports.List {
				if all := now(t).full.Lists; i < len(all) {
					return all[i].List
				}
				return reports.List{}
			}))
		}
		parts = append(parts, panel("basis", kit.Msg("web.reports.basis"), func(ctx context.Context) h.Node {
			return h.Fragment(design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.reports.basis.left"), Plain: true, Rows: func(t *rx.Track) []design.Row { return notCounted(ctx, page(t)) }}),
				says(func(t *rx.Track) []design.Sentence { return append(counted(ctx, page(t)), howCounted(ctx, page(t))...) }))
		}))
		return widgets.Stack(ctx, widgets.StackOpts{Items: parts})
	})
}
