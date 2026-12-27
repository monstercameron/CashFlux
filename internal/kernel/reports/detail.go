// SPDX-License-Identifier: MIT

package reports

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

// inside returns the rows that belong to the line.
func (r *report) inside(a asked, days lookback.Period, by lookback.By) ([]lookback.Row, error) {
	rows, err := r.book.Rows(days, a.side, a.within(by))
	if err != nil {
		return nil, err
	}
	rows = slices.DeleteFunc(rows, func(row lookback.Row) bool { return !strings.HasPrefix(row.Key, insideMark) })
	for i := range rows {
		rows[i].Key = strings.TrimPrefix(rows[i].Key, insideMark)
	}
	return rows, nil
}

// together puts everything into one row.
func together(domain.Transaction, counted.Line) []lookback.Part { return []lookback.Part{{Weight: 1}} }

func (r *report) detail(lineID string, most int) (Detail, error) {
	a, err := r.ask(lineID)
	if err != nil {
		return Detail{}, err
	}
	out := Detail{Income: a.side == lookback.In, PartsBy: a.partsBy}
	if out.Line, err = r.whole(a); err != nil {
		return Detail{}, err
	}
	unit := lookback.UnitFor(r.span.period())
	for _, part := range r.span.period().Steps(unit) {
		step, err := r.step(part.Period, unit)
		if err != nil {
			return Detail{}, err
		}
		rows, err := r.inside(a, part.Period, together)
		if err != nil {
			return Detail{}, err
		}
		point := Point{Step: step, Amount: r.zero()}
		if len(rows) > 0 {
			point.Amount = rows[0].Amount
		}
		out.Points = append(out.Points, point)
	}
	if out.Parts, err = r.partsOf(a); err != nil {
		return Detail{}, err
	}
	if out.Payments, out.Count, err = r.payments(a, most); err != nil {
		return Detail{}, err
	}
	err = r.elsewhere(a, &out)
	return out, err
}

// whole returns the line itself, with its part of everything on its side.
func (r *report) whole(a asked) (Line, error) {
	split := a.all[0].splitter
	if len(a.all) > 1 {
		split = splitter{by: a.within(together), line: func(key string) Line { return Line{ID: strings.Replace(key, insideMark, a.id, 1)} }}
	}
	list, err := r.lines(a.side, split, false)
	if err != nil {
		return Line{}, err
	}
	out := Line{Amount: r.zero()}
	if at := slices.IndexFunc(list.Lines, func(l Line) bool { return l.ID == a.id && l.Kind != NoRate }); at >= 0 {
		out = list.Lines[at]
	}
	named := a.last().named()
	out.ID, out.Name, out.Kind = a.id, named.Name, named.Kind
	return out, nil
}

// partsOf returns what a line is made of.
func (r *report) partsOf(a asked) ([]Line, error) {
	if a.partsBy == "" {
		return nil, nil
	}
	now, err := r.inside(a, r.span.period(), a.parts.by)
	if err != nil {
		return nil, err
	}
	var before []lookback.Row
	if r.before != nil {
		if before, err = r.inside(a, r.before.period(), a.parts.by); err != nil {
			return nil, err
		}
	}
	list, err := r.compare(now, before, a.parts.line, r.before != nil, false)
	return list.Lines, err
}

// payments returns the newest payments that count toward a line, and how many there are.
func (r *report) payments(a asked, most int) ([]Payment, int, error) {
	rows, err := r.inside(a, r.span.period(), lookback.ByTransaction())
	if err != nil {
		return nil, 0, err
	}
	amounts := map[string]money.Money{}
	for _, row := range rows {
		amounts[row.Key] = row.Amount
	}
	counter := counted.NewAsOf(r.all, r.links, r.rates, r.today)
	var out []Payment
	entries := r.book.Entries(r.span.period(), a.side)
	for i := len(entries) - 1; i >= 0 && len(out) < most; i-- {
		t := entries[i].Transaction
		amount, belongs := amounts[t.ID]
		if !belongs {
			continue
		}
		next := Payment{TransactionID: t.ID, Name: r.shop(t), Account: r.account[t.AccountID].Name, Day: day(t), Counted: amount}
		if back, ok := counter.Back(t.ID); ok {
			next.Returned = &back
		}
		paid, err := t.Amount.AbsChecked()
		if err != nil {
			return nil, 0, fmt.Errorf("reports: payment: %w", err)
		}
		countedAbs, err := amount.AbsChecked()
		if err != nil {
			return nil, 0, fmt.Errorf("reports: payment: %w", err)
		}
		if paid != countedAbs {
			next.Whole = &paid
		}
		out = append(out, next)
	}
	return out, len(rows), nil
}

// elsewhere names what a line is a part of, and where the rest of the app shows the same.
func (r *report) elsewhere(a asked, out *Detail) error {
	written := strings.Split(a.id, partMark)
	for i, c := range a.all {
		named := c.named()
		if i < len(a.all)-1 {
			named.ID = strings.Join(written[:i+1], partMark)
			out.PartOf = append(out.PartOf, named)
		}
		switch c.about {
		case aboutCategory:
			out.CategoryID = cmp.Or(c.key, None)
		case aboutMember:
			out.MemberID = cmp.Or(c.key, None)
		case aboutShop:
			out.Shop = named.Name
		case aboutTag:
			out.Tag = named.Name
		}
	}
	if len(a.all) > 1 || out.CategoryID == "" || out.CategoryID == None || out.Income {
		return nil
	}
	budgets, err := kernel.List(r.r, kernel.Budgets)
	if err != nil {
		return err
	}
	budgets = byName(budgets, func(b domain.Budget) (string, string) { return b.Name, b.ID })
	if at := slices.IndexFunc(budgets, func(b domain.Budget) bool { return b.TracksCategory(out.CategoryID) }); at >= 0 {
		out.BudgetID = budgets[at].ID
	}
	return nil
}
