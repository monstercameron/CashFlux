// SPDX-License-Identifier: MIT

package reports

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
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
func paperPage(ctx context.Context, rc *router.Context, area reports.API, phone rx.Getter[bool]) h.Node {
	r := newReport(ctx, rc, area, phone)
	data := design.ReadBy(ctx, r.asked, func(ctx context.Context, a asked) (opus, error) {
		page, err := area.Page(ctx, a.view())
		if err != nil || page.Empty {
			return opus{page: page}, err
		}
		full, err := area.Full(ctx, a.view())
		return opus{page, full}, err
	})
	return h.Fragment(design.Page(ctx, design.PageOpts{
		Title: kit.Msg("web.reports.full"),
		Main:  &widgets.Action{ID: "print", Label: kit.Msg("web.reports.print"), OnClick: func() { app.Go(ctx, func(ctx context.Context) { _ = design.Print(ctx) }) }},
		Opening: func(t *rx.Track) *design.Opening {
			now, ok := data.Get(t)
			if !ok || now.page.Empty {
				return nil
			}
			return &design.Opening{Answer: answer(ctx, now.page), Links: []widgets.Action{{ID: "back", Label: kit.Msg("web.reports.back"), OnClick: func() { design.SetWord(r.rc, viewKey, "") }}}}
		},
		Body: func(ctx context.Context) h.Node {
			return design.Load(ctx, design.LoadOpts[opus]{Data: data, Lines: 20, View: r.paper})
		},
	}), r.drawer(ctx))
}

// paperColumns are as many months or years as fit beside the names on a sheet of paper.
const paperColumns = 6

// halves are the table in pieces that stand below each other, because paper cannot be scrolled.
func (r *report) halves(ctx context.Context, table rx.Getter[reports.Table]) h.Node {
	names := func(t *rx.Track) string {
		var ids strings.Builder
		for _, column := range table(t).Columns {
			ids.WriteString(column.ID + " ")
		}
		return ids.String()
	}
	return h.Key(names, func(ctx context.Context, _ string) h.Node { // a table is told its columns once
		columns := len(table(rx.Untracked()).Columns)
		var parts []func(context.Context) h.Node
		for from := 0; from < columns; from += paperColumns {
			parts = append(parts, func(ctx context.Context) h.Node {
				return r.sheet(ctx, func(t *rx.Track) reports.Table { return piece(table(t), from, from+paperColumns) })
			})
		}
		return widgets.Stack(ctx, widgets.StackOpts{Items: parts})
	})
}

// sheet is a table with every column and every row, which widgets.MatrixTable does not print.
func (r *report) sheet(ctx context.Context, table rx.Getter[reports.Table]) h.Node {
	rows := rx.NewEqual([]widgets.MatrixRow(nil), nil)
	rx.WatchSync(ctx, func(t *rx.Track) { rows.Set(matrixRows(ctx, table(t))) })
	columns := []widgets.Column[widgets.MatrixRow]{{
		ID: "category", Title: kit.Msg("web.reports.table"), RowHeader: true,
		Value: func(row widgets.MatrixRow) string { return row.Label.Getter(ctx)(rx.Untracked()) },
	}}
	for i, step := range table(rx.Untracked()).Columns {
		columns = append(columns, widgets.Column[widgets.MatrixRow]{
			ID: step.ID, Title: r.heading(ctx, step, i == 0), Numeric: true, NoWrap: true,
			Value: func(row widgets.MatrixRow) string {
				if i < len(row.Values) {
					return row.Values[i]
				}
				return ""
			},
		})
	}
	cols := table(rx.Untracked()).Columns
	label := kit.Msg("web.reports.paper.table")
	if len(cols) > 1 {
		label = design.LiveText(ctx, func() string {
			return i18n.T(ctx, "web.reports.paper.tablePart", i18n.Str("from", r.columnName(cols[0], true)), i18n.Str("to", r.columnName(cols[len(cols)-1], false)))
		})
	} else if len(cols) == 1 {
		label = design.LiveText(ctx, func() string {
			return i18n.T(ctx, "web.reports.paper.tableOne", design.Named("name", r.columnName(cols[0], true)))
		})
	}
	return widgets.Table(ctx, widgets.TableOpts[widgets.MatrixRow]{
		Common: kit.Common{AriaLabel: label}, Columns: columns, Rows: rows, Dense: true, Ruled: true,
		Key: func(row widgets.MatrixRow) string { return row.ID },
	})
}

// piece is the table with some of its columns.
func piece(table reports.Table, from, to int) reports.Table {
	to = min(to, len(table.Columns))
	from = min(from, to)
	cut := func(row reports.TableRow) reports.TableRow { row.Cells = row.Cells[from:to]; return row }
	out := table
	out.Columns, out.In, out.Out, out.Kept, out.Rows = table.Columns[from:to], cut(table.In), cut(table.Out), cut(table.Kept), make([]reports.TableRow, len(table.Rows))
	for i, row := range table.Rows {
		out.Rows[i] = cut(row)
	}
	return out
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
				return design.Panel(ctx, widgets.PanelOpts{Common: kit.Common{ID: id}, Title: title, HeadingLevel: 2, Body: body})
			}
		}
		list := func(id string, title kit.Text, by func(*rx.Track) reports.By, of func(*rx.Track) reports.List) func(context.Context) h.Node {
			return func(ctx context.Context) h.Node {
				return design.Panel(ctx, widgets.PanelOpts{
					Common: kit.Common{ID: id}, Title: title, HeadingLevel: 2, Subtitle: kit.Fn(func(t *rx.Track) string { return inAll(ctx, of(t).Total) }),
					Body: func(ctx context.Context) h.Node {
						return design.Rows(ctx, design.RowsOpts{Label: title, Plain: true, Rows: func(t *rx.Track) []design.Row { return lineRows(ctx, page(t), of(t), by(t)) }})
					},
				})
			}
		}
		parts := []func(context.Context) h.Node{
			panel("sum", kit.Msg("web.reports.inOut"), func(ctx context.Context) h.Node {
				return h.Fragment(balance(ctx, page), h.If(func(t *rx.Track) bool { return dividesKept(ctx, page(t)) }, func(ctx context.Context) h.Node { return whereKept(ctx, page) }))
			}),
			panel("table", kit.Msg("web.reports.paper.table"), func(ctx context.Context) h.Node {
				return r.halves(ctx, func(t *rx.Track) reports.Table { return now(t).full.Table })
			}),
			list("went", kit.Msg("web.reports.went"), func(t *rx.Track) reports.By { return byIn(t, r, page(t).Ways) }, func(t *rx.Track) reports.List { return page(t).Went }),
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
