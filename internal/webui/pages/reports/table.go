// SPDX-License-Identifier: MIT

package reports

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The rows of the table that are no category.
const (
	inRow   = "row-in"
	outRow  = "row-out"
	keptRow = "row-kept"
)

// table has every category step by step. On a phone it shows one step at a time.
func (r *report) table(ctx context.Context) h.Node {
	data := design.ReadBy(ctx, r.asked, func(ctx context.Context, a asked) (reports.Table, error) { return r.area.Table(ctx, a.view()) })
	return design.Load(ctx, design.LoadOpts[reports.Table]{Data: data, Lines: 12, View: r.matrix})
}

func (r *report) matrix(ctx context.Context, table rx.Getter[reports.Table]) h.Node {
	rows := rx.NewEqual([]widgets.MatrixRow(nil), nil)
	rx.WatchSync(ctx, func(t *rx.Track) { rows.Set(matrixRows(ctx, table(t))) })
	return h.Key(func(t *rx.Track) string {
		var columns []string
		for _, step := range table(t).Columns {
			columns = append(columns, step.ID)
		}
		return strings.Join(columns, " ")
	}, func(ctx context.Context, _ string) h.Node {
		now := table(rx.Untracked())
		periods := make([]widgets.MatrixPeriod, len(now.Columns))
		for i, step := range now.Columns {
			periods[i] = widgets.MatrixPeriod{ID: step.ID, Label: r.heading(ctx, step, i == 0), Current: step.Running}
		}
		newest := rx.New("")
		if len(periods) > 0 {
			newest.Set(periods[len(periods)-1].ID)
		}
		return widgets.MatrixTable(ctx, widgets.MatrixTableOpts{
			Common: kit.Common{ID: "categories"}, Label: kit.Msg("web.reports.table"), Rows: rows, Periods: periods,
			SortByValue: true, ActivePeriod: newest,
			OnActivate: func(rowID, periodID string) {
				if slices.Contains([]string{inRow, outRow, keptRow}, rowID) {
					rowID = periodID
				}
				r.open(rowID)
			},
		})
	})
}

// heading is the name of a step over its column.
func (r *report) heading(ctx context.Context, step reports.Step, first bool) kit.Text {
	return design.LiveText(ctx, func() string { return r.columnName(step, first) })
}

// columnName is short, because there are up to twelve columns. The ids say which steps are months.
// The first month and each January have their year with them.
func (r *report) columnName(step reports.Step, first bool) string {
	if len(step.ID) == len(yearLayout) {
		return step.ID
	}
	name := design.ShortMonth(step.From)
	if first || step.From.Month() == time.January {
		name += " " + step.From.Format(yearLayout)
	}
	return name
}

func matrixRows(ctx context.Context, table reports.Table) []widgets.MatrixRow {
	row := func(id, name string, cells []money.Money, total bool) widgets.MatrixRow {
		out := make([]widgets.MatrixCell, len(cells))
		for i, amount := range cells {
			out[i] = widgets.MatrixCell{Text: design.Whole(amount), Sort: amount.Amount}
		}
		return widgets.MatrixRow{ID: id, Label: kit.Lit(name), Cells: out, Total: total}
	}
	out := []widgets.MatrixRow{
		row(inRow, i18n.T(ctx, "web.reports.in"), table.In.Cells, true),
		row(outRow, i18n.T(ctx, "web.reports.out"), table.Out.Cells, true),
		row(keptRow, i18n.T(ctx, "web.reports.kept"), table.Kept.Cells, true),
	}
	for _, line := range table.Rows {
		id, name := lineKey(line.Line), lineName(ctx, line.Line, reports.ByCategory)
		if line.Income && line.Line.Kind == reports.NoRate { // what went out in the same currency has a row of its own
			id, name = "in:"+id, i18n.T(ctx, "web.reports.line.noRateIn", i18n.Str("currency", line.Line.Amount.Currency))
		}
		out = append(out, row(id, name, line.Cells, false))
	}
	return out
}
