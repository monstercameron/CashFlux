// SPDX-License-Identifier: MIT

package reports

import (
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	mostColumns = 12
	mostOnPaper = 25 // lines of a list
)

// columns are the months of the time, or its years when there are too many months.
func (r *report) columns() (steps []lookback.Step, unit lookback.Unit, cut bool) {
	unit = lookback.ByMonth
	steps = r.span.period().Steps(unit)
	if len(steps) > mostColumns {
		unit = lookback.ByYear
		steps = r.span.period().Steps(unit)
	}
	if cut = len(steps) > mostColumns; cut {
		steps = steps[len(steps)-mostColumns:]
	}
	return steps, unit, cut
}

func (r *report) table() (Table, error) {
	columns, unit, cut := r.columns()
	out := Table{Cut: cut}
	whole, err := r.step(r.span.period(), unit)
	if err != nil {
		return Table{}, err
	}
	out.In.Total, out.Out.Total, out.Kept.Total = whole.In, whole.Out, whole.Kept
	for _, column := range columns {
		step, err := r.step(column.Period, unit)
		if err != nil {
			return Table{}, err
		}
		out.Columns = append(out.Columns, step)
		out.In.Cells = append(out.In.Cells, step.In)
		out.Out.Cells = append(out.Out.Cells, step.Out)
		out.Kept.Cells = append(out.Kept.Cells, step.Kept)
	}
	out.In.Income = true
	for _, side := range []lookback.Side{lookback.Out, lookback.In} {
		rows, err := r.tableRows(side, columns)
		if err != nil {
			return Table{}, err
		}
		out.Rows = append(out.Rows, rows...)
	}
	return out, nil
}

func (r *report) tableRows(side lookback.Side, columns []lookback.Step) ([]TableRow, error) {
	split := r.byCategory(side)
	rows, err := r.book.Rows(r.span.period(), side, split.by)
	if err != nil {
		return nil, err
	}
	type id struct{ key, noRate string }
	at := map[id]int{}
	out := make([]TableRow, 0, len(rows))
	for i, row := range rows {
		line := Line{Kind: NoRate}
		if row.NoRate == "" {
			line = split.line(row.Key)
		}
		line.Amount = row.Amount
		next := TableRow{Line: line, Income: side == lookback.In, Total: row.Amount}
		for range columns {
			next.Cells = append(next.Cells, money.Zero(row.Amount.Currency))
		}
		at[id{row.Key, row.NoRate}] = i
		out = append(out, next)
	}
	for i, column := range columns {
		cells, err := r.book.Rows(column.Period, side, split.by)
		if err != nil {
			return nil, err
		}
		for _, cell := range cells {
			out[at[id{cell.Key, cell.NoRate}]].Cells[i] = cell.Amount
		}
	}
	return out, nil
}

func (r *report) full() (Full, error) {
	table, err := r.table()
	if err != nil {
		return Full{}, err
	}
	out := Full{Table: table}
	for _, way := range r.ways() {
		if way.By == ByPayment || way.By == r.view.By {
			continue
		}
		list, err := r.list(lookback.Out, way.By, false)
		if err != nil {
			return Full{}, err
		}
		if list.Lines, err = r.largest(list.Lines, mostOnPaper); err != nil {
			return Full{}, err
		}
		out.Lists = append(out.Lists, WayList{Way: way, List: list})
	}
	return out, nil
}
