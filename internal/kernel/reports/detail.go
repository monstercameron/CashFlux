// SPDX-License-Identifier: MIT

package reports

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/lookback"
)

// inside returns the rows that belong to the line, those without an exchange rate as well.
func (r *report) inside(a asked, days lookback.Period, by lookback.By) ([]lookback.Row, error) {
	return r.book.Rows(days, a.side, a.within(by))
}

// comesTo returns what a line comes to in some days, and the currencies that are not in it.
func (r *report) comesTo(a asked, days lookback.Period) (kernel.Total, error) {
	rows, err := r.inside(a, days, together)
	if err != nil {
		return kernel.Total{}, err
	}
	return r.oneRow(rows), nil
}

// oneRow returns what rows with one key come to: its amount, and the currencies that are not in it.
func (r *report) oneRow(rows []lookback.Row) kernel.Total {
	out := kernel.Total{Amount: r.zero(), Missing: lookback.Currencies(rows)}
	if at := slices.IndexFunc(rows, func(row lookback.Row) bool { return row.NoRate == "" }); at >= 0 {
		out.Amount = rows[at].Amount
	}
	return out
}

// together puts everything into one row.
func together(domain.Transaction, counted.Line) []lookback.Part { return []lookback.Part{{Weight: 1}} }

func (r *report) detail(lineID string, most int) (Detail, error) {
	a, err := r.ask(lineID)
	if err != nil {
		return Detail{}, err
	}
	out := Detail{Income: a.side == lookback.In, PartsBy: a.partsBy}
	if err = r.whole(a, &out); err != nil {
		return Detail{}, err
	}
	unit := lookback.UnitFor(r.span.period())
	for _, part := range r.span.period().Steps(unit) {
		step, err := r.step(part.Period, unit)
		if err != nil {
			return Detail{}, err
		}
		sum, err := r.comesTo(a, part.Period)
		if err != nil {
			return Detail{}, err
		}
		out.Points = append(out.Points, Point{Step: step, Amount: sum.Amount, Missing: sum.Missing})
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

// whole fills in the line itself, with its part of everything on its side, and what is missing from it.
func (r *report) whole(a asked, out *Detail) error {
	split := a.all[0].splitter
	if len(a.all) > 1 {
		inside := a.within(together)
		split = splitter{
			// Everything else has a row as well, because the line is a part of it all.
			by: func(t domain.Transaction, line counted.Line) []lookback.Part {
				parts := inside(t, line)
				for i, part := range parts {
					parts[i] = lookback.Part{Key: a.id, Weight: part.Weight}
					if part.Out {
						parts[i].Key = ""
					}
				}
				return parts
			},
			line: func(key string) Line { return Line{ID: key} },
		}
	}
	list, err := r.lines(a.side, split, false)
	if err != nil {
		return err
	}
	out.Line = Line{Amount: r.zero()}
	if at := slices.IndexFunc(list.Lines, func(l Line) bool { return l.ID == a.id && l.Kind != NoRate }); at >= 0 {
		out.Line = list.Lines[at]
	}
	named := a.last().named()
	out.Line.ID, out.Line.Name, out.Line.Kind = a.id, named.Name, named.Kind
	now, err := r.comesTo(a, r.span.period())
	if err != nil {
		return err
	}
	out.Missing = now.Missing
	if r.before == nil {
		return nil
	}
	before, err := r.comesTo(a, r.before.period())
	if err != nil {
		return err
	}
	out.BeforeMissing = before.Missing
	return nil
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

// payments returns the newest payments that belong to a line, and how many there are.
func (r *report) payments(a asked, most int) ([]Payment, int, error) {
	counter := counted.NewAsOf(r.all, r.links, r.rates, r.today)
	inside := a.within(together)
	var out []Payment
	count := 0
	for _, entry := range slices.Backward(r.book.Entries(r.span.period(), a.side)) {
		amount, belongs, err := entry.Share(inside)
		if err != nil {
			return nil, 0, err
		}
		if !belongs {
			continue
		}
		if count++; len(out) >= most {
			continue
		}
		t := entry.Transaction
		next := Payment{TransactionID: t.ID, Name: r.shop(t), Account: r.account[t.AccountID].Name, Day: day(t), Counted: amount, NoRate: entry.NoRate}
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
	return out, count, nil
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
	budgets, err := kernelread.HeldBudgets(r.r)
	if err != nil {
		return err
	}
	member := ""
	if len(r.view.MemberIDs) == 1 {
		member = r.view.MemberIDs[0]
	}
	if counting := budgeting.BudgetsOfSpending(out.CategoryID, member, r.categories, budgets); len(counting) > 0 {
		out.BudgetID = counting[0].ID
	}
	return nil
}
