// SPDX-License-Identifier: MIT

package studio

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The tests that only steps of earlier versions have.
const (
	atLeast Test = "atLeast"
	atMost  Test = "atMost"
)

// cell is one column of a row: words, a value or a day. All are empty when the row has nothing there.
type cell struct {
	words string
	// unnamed is the id of a record that a page has to name.
	unnamed string
	value   *figures.Value
	day     time.Time
	// lacks is the currency whose exchange rate the value would need.
	lacks string
}

// columnsOf returns the columns records have between steps.
func columnsOf(of Listed) []Column {
	name, amount := column("name", OfWords), column("amount", OfAmounts)
	limits := []Column{column("limit", OfAmounts), column("used", OfNumbers)}
	days := []Column{column("day", OfDays), column("month", OfDays)}
	kind := column("kind", OfWords)
	switch of {
	case Accounts:
		return []Column{name, kind, amount}
	case Budgets:
		return append([]Column{name, column("category", OfWords), kind, amount}, limits...)
	case Goals:
		return append([]Column{name, kind, amount}, limits...)
	case Bills:
		return append([]Column{name, column("account", OfWords), column("status", OfWords), amount}, days...)
	case Tasks:
		return append([]Column{name, column("status", OfWords), kind}, days...)
	case Categories:
		return []Column{name, amount}
	}
	return append([]Column{name, column("category", OfWords), column("account", OfWords), kind, amount, column("signed", OfAmounts)}, days...)
}

func column(name string, kind ColumnKind) Column {
	return Column{Name: name, Label: Label{Code: "studio.column." + name}, Kind: kind}
}

// column finds a column by its name.
func (r result) column(field, name string) (Column, error) {
	at := slices.IndexFunc(r.columns, func(c Column) bool { return c.Name == name })
	if at < 0 {
		return Column{}, badStep(field, ProblemColumn)
	}
	return r.columns[at], nil
}

// cell returns what a row has in a column.
func (m *moment) cell(r record, column string) cell {
	worth := func(amount *money.Money) cell {
		switch {
		case r.value != nil:
			return cell{value: r.value}
		case r.nothing:
			return cell{}
		case amount == nil:
			return cell{lacks: r.lacks}
		}
		v := m.amount(amount.Amount)
		return cell{value: &v}
	}
	switch column {
	case "name":
		if r.ID == budgeting.EverydayID && r.Title == "" {
			return cell{unnamed: r.ID}
		}
		return cell{words: r.Title}
	case "category":
		return cell{words: r.category}
	case "account":
		return cell{words: r.account}
	case "kind":
		return cell{words: r.kind}
	case "status":
		return cell{words: r.status}
	case "amount":
		return worth(r.size)
	case "signed":
		return worth(r.signed)
	case "limit":
		return worth(r.limit)
	case "used":
		if r.Of == nil {
			return cell{}
		}
		used := figures.Count(r.Used)
		return cell{value: &used}
	case "month":
		if !r.Day.IsZero() {
			return cell{day: dateutil.MonthStart(r.Day)}
		}
	}
	return cell{day: r.Day}
}

// only returns the part of a transaction whose lines fit, which is all of it when it is not split. It is
// false when none does. Where some lines are left out, all that is said, added up and sorted is the part.
func (r record) only(fits func(part) bool) (record, bool, error) {
	if len(r.parts) == 0 {
		return r, fits(part{category: r.category}), nil
	}
	left := slices.DeleteFunc(slices.Clone(r.parts), func(p part) bool { return !fits(p) })
	if len(left) == 0 {
		return record{}, false, nil
	}
	if len(left) == len(r.parts) {
		return r, true, nil
	}
	out := r
	out.parts = left
	if out.Whole == nil {
		out.Whole = r.Amount
	}
	var err error
	if out.Amount, err = sumOf(left, func(p part) *money.Money { return &p.booked }); err != nil {
		return record{}, false, err
	}
	if out.size, err = sumOf(left, func(p part) *money.Money { return p.size }); err != nil {
		return record{}, false, err
	}
	if out.signed, err = sumOf(left, func(p part) *money.Money { return p.signed }); err != nil {
		return record{}, false, err
	}
	out.height = nil
	if out.signed != nil {
		height, err := out.signed.AbsChecked()
		if err != nil {
			return record{}, false, err
		}
		out.height = &height
	}
	if out.category, err = largestPart(left); err != nil {
		return record{}, false, err
	}
	out.About = out.category
	return out, true, nil
}

// sumOf adds up an amount of parts. It is nil when they have none, because an exchange rate is missing.
func sumOf(parts []part, of func(part) *money.Money) (*money.Money, error) {
	first := of(parts[0])
	if first == nil {
		return nil, nil
	}
	sum := *first
	for _, p := range parts[1:] {
		var err error
		if sum, err = sum.Add(*of(p)); err != nil {
			return nil, err
		}
	}
	return &sum, nil
}

// largestPart returns the category of the largest part, of equal ones the first.
func largestPart(parts []part) (string, error) {
	id, most := "", int64(-1)
	for _, p := range parts {
		size, err := p.booked.AbsChecked()
		if err != nil {
			return "", err
		}
		if size.Amount > most {
			id, most = p.category, size.Amount
		}
	}
	return id, nil
}

// split returns a transaction as one row for each category in it.
func (r record) split() ([]record, error) {
	if len(r.parts) == 0 {
		return []record{r}, nil
	}
	var out []record
	seen := map[string]bool{}
	for _, line := range r.parts {
		category := line.category
		if seen[category] {
			continue
		}
		seen[category] = true
		row, _, err := r.only(func(p part) bool { return p.category == category })
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, nil
}

// keep keeps the rows whose column passes a test. An amount without an exchange rate passes none, and
// its currency is named. Of a split transaction only the lines of a category stay.
func (m *moment) keep(in result, name string, test Test, value string) (result, error) {
	if name == "" || test == "" {
		return result{}, errWaiting
	}
	column, err := in.column("column", name)
	if err != nil {
		return result{}, err
	}
	passes, err := passing(column, test, strings.TrimSpace(value))
	if err != nil {
		return result{}, err
	}
	out := in
	out.rows, out.chart = nil, nil
	for _, row := range in.rows {
		if name == "category" {
			part, ok, err := row.only(func(p part) bool { return passes(cell{words: p.category}) })
			if err != nil {
				return result{}, err
			}
			if ok {
				out.rows = append(out.rows, part)
			}
			continue
		}
		c := m.cell(row, name)
		if c.lacks != "" {
			out.missing = union(out.missing, []string{c.lacks})
		} else if passes(c) {
			out.rows = append(out.rows, row)
		}
	}
	return out, nil
}

// passing returns the test of a column.
func passing(column Column, test Test, value string) (func(cell) bool, error) {
	if value == "" && (column.Kind != OfWords || test == Contains) {
		return nil, errWaiting
	}
	switch column.Kind {
	case OfWords:
		switch test {
		case Is, IsNot:
			return func(c cell) bool { return strings.EqualFold(strings.TrimSpace(c.words), value) == (test == Is) }, nil
		case Contains:
			return func(c cell) bool { return strings.Contains(strings.ToLower(c.words), strings.ToLower(value)) }, nil
		}
	case OfDays:
		return passingDay(column, test, value)
	default:
		if !knownNumericTest(test) {
			break
		}
		want, err := typedNumber(value)
		if err != nil {
			return nil, err
		}
		return func(c cell) bool { return c.value != nil && holds(test, c.value.Compare(want)) }, nil
	}
	return nil, badStep("test", ProblemColumn)
}

// passingDay compares days with a day like 2026-12-24 or with a whole month like 2026-12.
func passingDay(column Column, test Test, value string) (func(cell) bool, error) {
	if test == Contains {
		return func(c cell) bool { return !c.day.IsZero() && strings.Contains(c.day.Format(time.DateOnly), value) }, nil
	}
	if !knownNumericTest(test) {
		return nil, badStep("test", ProblemColumn)
	}
	whole := column.Name == "month"
	want, err := time.Parse(time.DateOnly, value)
	if err != nil {
		if want, err = time.Parse("2006-01", value); err != nil {
			return nil, badStep("value", ProblemChoose)
		}
		whole = true
	}
	if whole {
		want = dateutil.MonthStart(want)
	}
	return func(c cell) bool {
		day := c.day
		if day.IsZero() {
			return false
		}
		if whole {
			day = dateutil.MonthStart(day)
		}
		return holds(test, day.Compare(want))
	}, nil
}

func holds(test Test, order int) bool {
	switch test {
	case Is:
		return order == 0
	case IsNot:
		return order != 0
	case More:
		return order > 0
	case Less:
		return order < 0
	case atLeast:
		return order >= 0
	case atMost:
		return order <= 0
	}
	return false
}

// typedNumber reads the number that a column is compared with.
func typedNumber(value string) (figures.Value, error) {
	v, err := work(value, figures.NewSet(nil))
	if err != nil || v.Unit != figures.Typed {
		return figures.Value{}, badStep("value", ProblemFormula)
	}
	return v, nil
}

// tally puts one column together.
type tally struct {
	rows, count        int
	total, least, most figures.Value
	missing            []string
}

func (t *tally) add(c cell) error {
	t.rows++
	switch {
	case c.lacks != "":
		t.missing = union(t.missing, []string{c.lacks})
		return nil
	case c.value == nil:
		return nil
	case t.count == 0:
		t.total, t.least, t.most = *c.value, *c.value, *c.value
		t.count++
		return nil
	}
	if c.value.Compare(t.least) < 0 {
		t.least = *c.value
	}
	if c.value.Compare(t.most) > 0 {
		t.most = *c.value
	}
	t.count++
	var err error
	t.total, err = t.total.Plus(*c.value)
	return err
}

// result returns what a column comes to. Nothing added up is nothing, but nothing has no average.
func (t tally) result(sum Sum, nothing figures.Value) (figures.Value, error) {
	var out figures.Value
	var err error
	switch {
	case sum == Rows:
		return figures.Count(t.rows), nil
	case t.count == 0 && sum == Added:
		out = nothing
	case t.count == 0:
		return out, &figures.Problem{Reason: figures.NoValue}
	case sum == Average:
		out, err = t.total.Over(t.count)
	case sum == Smallest:
		out = t.least
	case sum == Greatest:
		out = t.most
	default:
		out = t.total
	}
	out.Missing = union(out.Missing, t.missing)
	return out, err
}

// addUp puts a column together, for all rows or for each different value of another column.
func (m *moment) addUp(in result, s Step) (result, error) {
	counted := Column{Name: "amount", Label: Label{Code: "studio.column.count"}, Kind: OfNumbers}
	switch s.Sum {
	case Rows:
	case Added, Average, Smallest, Greatest:
		if s.Column == "" {
			return result{}, errWaiting
		}
		var err error
		if counted, err = in.column("column", s.Column); err != nil {
			return result{}, err
		}
		if counted.Kind != OfAmounts && counted.Kind != OfNumbers {
			return result{}, badStep("column", ProblemColumn)
		}
	default:
		return result{}, errWaiting
	}
	nothing := figures.Count(0)
	if counted.Kind == OfAmounts {
		nothing = m.amount(0)
	}
	if s.By != "" {
		return m.groups(in, s, counted, nothing)
	}
	var all tally
	for _, row := range in.rows {
		if err := all.add(m.cell(row, s.Column)); err != nil {
			return result{}, err
		}
	}
	v, err := all.result(s.Sum, nothing)
	if err != nil {
		return result{}, err
	}
	v.Missing = union(v.Missing, in.missing)
	return result{value: &v, link: in.link, about: in.about}, nil
}

// groups makes a row for each different value of a column: days and months in their order, others the
// largest first.
func (m *moment) groups(in result, s Step, counted Column, nothing figures.Value) (result, error) {
	by, err := in.column("by", s.By)
	if err != nil {
		return result{}, err
	}
	if by.Kind != OfWords && by.Kind != OfDays {
		return result{}, badStep("by", ProblemColumn)
	}
	keys, sums := map[string]cell{}, map[string]*tally{}
	var order []string
	for _, row := range in.rows {
		rows := []record{row}
		if s.By == "category" {
			if rows, err = row.split(); err != nil {
				return result{}, err
			}
		}
		for _, row := range rows {
			key := m.cell(row, s.By)
			id := cmp.Or(key.words, key.unnamed)
			if by.Kind == OfDays {
				if key.day.IsZero() {
					continue
				}
				id = key.day.Format(time.DateOnly)
			}
			if sums[id] == nil {
				keys[id], sums[id], order = key, &tally{}, append(order, id)
			}
			if err := sums[id].add(m.cell(row, s.Column)); err != nil {
				return result{}, err
			}
		}
	}
	counted.Name = "amount"
	out := result{table: true, grouped: true, columns: []Column{by, counted}, by: by, missing: in.missing, link: in.link, about: in.about}
	for _, id := range order {
		out.missing = union(out.missing, sums[id].missing)
		v, err := sums[id].result(s.Sum, nothing)
		if figures.ProblemOf(err) != nil {
			continue // Nothing in it has a value.
		}
		if err != nil {
			return result{}, err
		}
		row, err := m.group(id, by, keys[id], v)
		if err != nil {
			return result{}, err
		}
		out.rows = append(out.rows, row)
	}
	slices.SortStableFunc(out.rows, func(a, b record) int {
		return cmp.Or(a.Day.Compare(b.Day), b.value.Size().Compare(a.value.Size()), b.value.Compare(*a.value))
	})
	return out, nil
}

// group returns the row of a group.
func (m *moment) group(id string, by Column, key cell, v figures.Value) (record, error) {
	row := record{Row: Row{ID: id, Title: key.words, Day: key.day}, value: &v}
	switch by.Name {
	case "category":
		row.category = key.words
	case "account":
		row.account = key.words
	case "kind":
		row.kind = key.words
	case "status":
		row.status = key.words
	}
	shown, err := m.value(v, Number)
	if err != nil {
		return record{}, err
	}
	if shown.Kind == Amount {
		row.Amount = &shown.Money
	} else {
		row.Value = shown
	}
	return row, nil
}
