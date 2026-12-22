// SPDX-License-Identifier: MIT

package reports

import (
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

// asked is a line that somebody wants to look into.
type asked struct {
	splitter
	id   string
	key  string // of the line, in splitter
	side lookback.Side
	// parts splits the line further.
	parts   splitter
	partsBy PartsBy
}

// ask finds out what a line id means.
func (f *facts) ask(lineID string) (asked, error) {
	out := asked{id: lineID, parts: f.byCategory(lookback.Out), partsBy: Categories}
	gone := fmt.Errorf("%w (line %q)", kernel.ErrNotFound, lineID)
	kind, key, named := strings.Cut(lineID, ":")
	out.key = key
	switch {
	case lineID == FeesID:
		out.splitter, out.key = f.charges(), FeesID
	case lineID == severalID:
		out.splitter, out.key = f.byTag(), severalID
	case named && kind+":" == shopID:
		out.splitter = f.splitter(ByShop, lookback.Out)
	case named && kind+":" == tagID:
		out.splitter = f.byTag()
	case named && kind+":" == memberID:
		if _, known := f.member[key]; !known && key != "" {
			return asked{}, gone
		}
		out.splitter = f.byMember()
	case named && kind+":" == classID:
		if key != "" && classKind(key) == NoValue {
			return asked{}, gone
		}
		out.splitter = f.byClass()
	case named && kind+":" == FieldPrefix:
		field, value, _ := strings.Cut(key, ":")
		if _, known := f.way(By(FieldPrefix + field)); !known {
			return asked{}, gone
		}
		out.splitter, out.key = f.byField(field), value
	default:
		return f.askCategory(lineID)
	}
	return out, nil
}

func (f *facts) askCategory(lineID string) (asked, error) {
	id, income := strings.CutPrefix(lineID, incomeID)
	out := asked{id: lineID, key: id, partsBy: Shops}
	prefix := ""
	if income {
		out.side, prefix = lookback.In, incomeID
	}
	out.parts = f.splitter(ByShop, out.side)
	if id == None {
		out.splitter, out.key = f.byCategory(out.side), ""
		return out, nil
	}
	if _, known := f.category[id]; !known {
		return asked{}, fmt.Errorf("%w (category %q)", kernel.ErrNotFound, id)
	}
	out.splitter = splitter{
		by: lookback.ByCategory(func(categoryID string) string {
			if _, inside := f.under(id, categoryID); inside {
				return id
			}
			return ""
		}),
		line: func(key string) Line {
			if key == "" {
				return Line{} // everything else
			}
			return f.categoryLine(prefix, id)
		},
	}
	if f.root(id) == id {
		out.splitter = f.byCategory(out.side) // the very list of the page, with the same percentages
	}
	if slices.ContainsFunc(f.categories, func(c domain.Category) bool { return c.ParentID == id }) {
		out.partsBy = Subcategories
		out.parts = splitter{
			by: lookback.ByCategory(func(categoryID string) string {
				child, _ := f.under(id, categoryID)
				return child
			}),
			line: func(key string) Line {
				if key == id {
					return Line{Name: f.category[id].Name}
				}
				return f.categoryLine(prefix, key)
			},
		}
	}
	return out, nil
}

// under reports whether a category is another one or below it, and which of the categories right
// below that one it belongs to; it is the other one itself when it is none of them.
func (f *facts) under(id, categoryID string) (child string, inside bool) {
	child = id
	for range len(f.categories) {
		switch categoryID {
		case id:
			return child, true
		case "":
			return "", false
		}
		child, categoryID = categoryID, f.category[categoryID].ParentID
	}
	return "", false
}

// The two halves of what within splits.
const (
	insideMark  = "+"
	outsideMark = "-"
)

// within splits only what belongs to the line. Everything else has one row, outsideMark. The shares
// of a payment stay those of the line, so that the rows add up to it.
func (a asked) within(by lookback.By) lookback.By {
	return func(t domain.Transaction, line counted.Line) []lookback.Part {
		parts := a.by(t, line)
		for i, part := range parts {
			if part.Key != a.key {
				parts[i].Key = outsideMark
				continue
			}
			parts[i].Key = insideMark + by(t, line)[0].Key
		}
		return parts
	}
}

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

// all puts everything into one row.
func all(domain.Transaction, counted.Line) []lookback.Part { return []lookback.Part{{Weight: 1}} }

func (r *report) detail(lineID string, most int) (Detail, error) {
	a, err := r.ask(lineID)
	if err != nil {
		return Detail{}, err
	}
	out := Detail{Income: a.side == lookback.In, PartsBy: a.partsBy}
	list, err := r.lines(a.side, a.splitter, false)
	if err != nil {
		return Detail{}, err
	}
	out.Line = Line{Amount: r.zero()}
	if at := slices.IndexFunc(list.Lines, func(l Line) bool { return l.ID == lineID && l.Kind != NoRate }); at >= 0 {
		out.Line = list.Lines[at]
	} else {
		named := a.line(a.key)
		out.Line.ID, out.Line.Name, out.Line.Kind = lineID, named.Name, named.Kind
	}
	unit := lookback.UnitFor(r.span.period())
	for _, part := range r.span.period().Steps(unit) {
		step, err := r.step(part.Period, unit)
		if err != nil {
			return Detail{}, err
		}
		rows, err := r.inside(a, part.Period, all)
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

func (r *report) partsOf(a asked) ([]Line, error) {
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
	counter := counted.New(r.all, r.links, r.rates)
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
		if paid != amount {
			next.Whole = &paid
		}
		out = append(out, next)
	}
	return out, len(rows), nil
}

// elsewhere says where the rest of the app shows the same.
func (r *report) elsewhere(a asked, out *Detail) error {
	switch kind, _, named := strings.Cut(a.id, ":"); {
	case a.partsBy != Categories:
		out.CategoryID = a.key
		if a.key == "" {
			out.CategoryID = None
		}
	case named && kind+":" == memberID:
		out.MemberID = a.key
		if a.key == "" {
			out.MemberID = None
		}
	case named && kind+":" == shopID:
		out.Shop = out.Line.Name
	case named && kind+":" == tagID:
		out.Tag = out.Line.Name
	}
	if out.CategoryID == "" || out.CategoryID == None || out.Income {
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
