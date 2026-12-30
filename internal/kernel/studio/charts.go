// SPDX-License-Identifier: MIT

package studio

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/lookback"
)

const (
	// mostSlices is how many categories a chart of shares shows before the rest is joined.
	mostSlices = 5
	// wholeShare is a whole in hundredths of a percent.
	wholeShare = 10000
)

// dot is a month of a chart before it is rounded. ok is false for a gap.
type dot struct {
	day        time.Time
	first      figures.Value
	second     *figures.Value
	ok, nought bool
}

func (m *moment) showChart(out *Shown, c ChartOf, p lookback.Period) error {
	c = c.fitting()
	if c.Months > maxChartMonths {
		return badStep("months", ProblemChoose)
	}
	if c.CategoryID != "" && !m.hasCategory(c.CategoryID) {
		return goneError{"category", c.CategoryID}
	}
	out.About = m.about("", c.CategoryID, cmp.Or(c.Tag, c.FieldValue), "")
	if c.Over == Shares {
		return m.showShares(out, p)
	}
	first := m.began(c.Over)
	months := slices.DeleteFunc(m.months(c.Months), func(month lookback.Period) bool { return month.To.Before(first) })
	span := lookback.Period{From: months[0].From, To: m.today}
	out.Link = Link{Reports: true, MemberID: m.memberID, From: span.From, To: span.To}
	if c.CategoryID != "" || c.Tag != "" { // Reports is always about all of them
		out.Link = Link{Of: Transactions, CategoryID: c.CategoryID, Tag: c.Tag, MemberID: m.memberID, From: span.From, To: span.To}
	}
	var dots []dot
	var err error
	switch c.Over {
	case NetWorth:
		out.Link = Link{Worth: true, MemberID: m.memberID}
		dots, out.Missing, err = m.worth(months)
	case Flow:
		dots, out.Missing, err = m.flow(months)
	case Spending, Income, Left:
		dots, out.Missing, err = m.limited(c, months)
	case OfFigure:
		out.Link = m.linkOf(c.Formula, span)
		dots, out.Missing, err = m.overMonths(c.Formula, months)
	default:
		return errWaiting
	}
	if err != nil {
		return err
	}
	out.Empty = !slices.ContainsFunc(dots, func(d dot) bool { return d.ok && !d.nought })
	if out.Empty {
		return nil
	}
	if err := m.points(out, dots, m.shownAs(c.Formula)); err != nil {
		return err
	}
	return m.say(out, c.Over, dots, m.shownAs(c.Formula), first)
}

// began returns the day from which a chart knows something. Before the first record nobody does, not even
// that there was nothing. A balance can be known without any transaction.
func (m *moment) began(over ChartKind) time.Time {
	if over != NetWorth && over != OfFigure {
		return m.firstEntry()
	}
	return ledger.Begins(m.accountsInView(), m.records.Data.Transactions, m.now)
}

func (m *moment) accountsInView() []domain.Account {
	mine := m.whose("")
	return slices.DeleteFunc(slices.Clone(m.records.Data.Accounts), func(a domain.Account) bool { return !mine.account(a) })
}

// months returns the last months, the current one up to today.
func (m *moment) months(count int) []lookback.Period {
	if count <= 0 {
		count = 6
	}
	count = min(count, maxChartMonths)
	start := dateutil.MonthStart(m.today)
	out := make([]lookback.Period, 0, count)
	for i := count - 1; i >= 0; i-- {
		out = append(out, lookback.Month(dateutil.AddMonths(start, -i)).Until(m.today))
	}
	return out
}

// worth is what is owned without what is owed at the end of each month. It asks the same function as
// the net worth page.
func (m *moment) worth(months []lookback.Period) ([]dot, []string, error) {
	rated := ledger.Convertible(m.accountsInView(), m.rates)
	ends := make([]time.Time, len(months))
	for i, month := range months {
		ends[i] = month.To.AddDate(0, 0, 1)
	}
	sheets, err := balancesheet.Series(rated, m.records.Data.Transactions, ends, m.rates)
	if err != nil {
		return nil, nil, err
	}
	miss, err := balancesheet.MissingOver(m.accountsInView(), m.records.Data.Transactions, ends, m.rates)
	if err != nil {
		return nil, nil, err
	}
	out := make([]dot, len(months))
	for i, month := range months {
		out[i] = dot{day: month.To, first: m.amount(sheets[i].NetMinor), ok: true, nought: len(rated) == 0}
	}
	return out, miss.Net, nil
}

func (m *moment) flow(months []lookback.Period) (out []dot, missing []string, err error) {
	book, err := m.lines(m.flowAsked())
	if err != nil {
		return nil, nil, err
	}
	for _, month := range months {
		flow, err := book.Flow(month)
		if err != nil {
			return nil, nil, err
		}
		spent := m.amount(flow.Out.Amount.Amount)
		out = append(out, dot{day: month.To, first: m.amount(flow.In.Amount.Amount), second: &spent, ok: true, nought: flow.Kept.Entries == 0})
		missing = union(missing, flow.In.NoRate, flow.Out.NoRate)
	}
	return out, missing, nil
}

// limited is what was spent, came in or was left in each month in a category, with a tag or with the
// value of a field.
func (m *moment) limited(c ChartOf, months []lookback.Period) (out []dot, missing []string, err error) {
	if c.FieldKey != "" && c.FieldValue == "" {
		return nil, nil, errWaiting
	}
	categories, accounts := m.below(c.CategoryID), m.accounts()
	asked := lookback.Asked{Line: func(t domain.Transaction, line counted.Line) bool {
		return (m.memberID == "" || t.LineBelongsTo(line.Split, accounts[t.AccountID], m.memberID)) &&
			(categories == nil || categories[line.CategoryID]) && (c.Tag == "" || hasTag(t, c.Tag)) &&
			(c.FieldKey == "" || strings.EqualFold(fieldValue(t, c.FieldKey), c.FieldValue))
	}}
	if len(months) > 0 {
		asked.From, asked.To = months[0].From, months[len(months)-1].To
	}
	book, err := m.lines(asked)
	if err != nil {
		return nil, nil, err
	}
	for _, month := range months {
		flow, err := book.Flow(month)
		if err != nil {
			return nil, nil, err
		}
		sum := map[ChartKind]lookback.Sum{Spending: flow.Out, Income: flow.In, Left: flow.Kept}[c.Over]
		out = append(out, dot{day: month.To, first: m.amount(sum.Amount.Amount), ok: true, nought: sum.Entries == 0})
		missing = union(missing, sum.NoRate)
	}
	return out, missing, nil
}

// fieldValue is what somebody filled in in a field of the household's own.
func fieldValue(t domain.Transaction, key string) string {
	value, ok := t.Custom[key]
	if !ok || value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

// overMonths works out a formula for each month. A month in which it cannot be worked out is a gap. It
// is a problem only when no month works.
func (m *moment) overMonths(source string, months []lookback.Period) (out []dot, missing []string, err error) {
	if strings.TrimSpace(source) == "" {
		return nil, nil, errWaiting
	}
	parsed, err := figures.Read(source)
	if err != nil {
		return nil, nil, err
	}
	var failed error
	worked := false
	for _, month := range months {
		if err := kernel.Turn(m.r); err != nil {
			return nil, nil, err
		}
		book, err := m.figures(month)
		if err != nil {
			return nil, nil, err
		}
		v, err := parsed.Work(book)
		if err == nil && !chartableUnit(v.Unit) {
			err = &figures.Problem{Reason: figures.Unreadable}
		}
		if err != nil {
			failed = err
			out = append(out, dot{day: month.To})
			continue
		}
		worked = true
		out, missing = append(out, dot{day: month.To, first: v, ok: true}), union(missing, v.Missing)
	}
	if !worked {
		return nil, nil, failed
	}
	return out, missing, nil
}

func (m *moment) points(out *Shown, dots []dot, shown ValueKind) error {
	for _, d := range dots {
		point := Point{Day: d.day}
		if d.ok {
			var err error
			if point.Value, err = m.value(d.first, shown); err != nil {
				return err
			}
			if d.second != nil {
				if point.Second, err = m.value(*d.second, shown); err != nil {
					return err
				}
			}
		}
		out.Points = append(out.Points, point)
	}
	return nil
}

// say finds the one sentence of a chart over time. first is the day the records begin.
func (m *moment) say(out *Shown, over ChartKind, dots []dot, shown ValueKind, first time.Time) error {
	dots = slices.DeleteFunc(slices.Clone(dots), func(d dot) bool { return !d.ok })
	switch over {
	case Flow:
		kept := m.amount(0)
		for _, d := range dots {
			month, err := d.first.Minus(*d.second)
			if err != nil {
				return err
			}
			if kept, err = kept.Plus(month); err != nil {
				return err
			}
		}
		value, err := m.value(kept.Size(), shown)
		if err != nil {
			return err
		}
		out.Says = Message{Kind: Kept, Value: *value}
		if kept.Sign() < 0 {
			out.Says.Kind = Overspent
		}
		return nil
	case Spending, Income:
		return m.sayMost(out, dots, shown)
	}
	if over != NetWorth { // It is as whole today as at the end of a month. Others need all days of a month.
		dots = slices.DeleteFunc(dots, func(d dot) bool {
			return d.day.AddDate(0, 0, 1).Day() != 1 || dateutil.MonthStart(d.day).Before(first)
		})
	}
	if len(dots) < 2 {
		return nil
	}
	if over != NetWorth && slices.ContainsFunc(dots, func(d dot) bool { return d.nought || d.first.Sign() == 0 }) {
		// What comes every few months neither rose nor fell because it did not come in the last one.
		return m.sayMost(out, dots, shown)
	}
	from, last := dots[0], dots[len(dots)-1]
	change, err := last.first.Minus(from.first)
	if err != nil {
		return err
	}
	out.Says = Message{Kind: Same, Since: from.day, Day: last.day}
	for _, one := range []struct {
		into *Value
		from figures.Value
	}{{&out.Says.From, from.first}, {&out.Says.Value, last.first}, {&out.Says.Change, change.Size()}} {
		value, err := m.value(one.from, shown)
		if err != nil {
			return err
		}
		*one.into = *value
	}
	switch change.Sign() {
	case 1:
		out.Says.Kind = Rose
	case -1:
		out.Says.Kind = Fell
	}
	return nil
}

// sayMost names the month with the most, if there is one with anything.
func (m *moment) sayMost(out *Shown, dots []dot, shown ValueKind) error {
	most := slices.MaxFunc(dots, func(a, b dot) int { return a.first.Compare(b.first) })
	if most.first.Sign() <= 0 {
		return nil
	}
	value, err := m.value(most.first, shown)
	if err != nil {
		return err
	}
	out.Says = Message{Kind: Highest, Day: most.day, Value: *value}
	return nil
}

// showShares splits the spending of the tile's time into its largest categories and the rest.
func (m *moment) showShares(out *Shown, p lookback.Period) error {
	rows, missing, err := m.spending(List{}, p)
	if err != nil {
		return err
	}
	out.Link = Link{Reports: true, MemberID: m.memberID, From: p.From, To: p.Until(m.today).To}
	out.Missing, out.Empty = missing, len(rows) == 0
	if out.Empty {
		return nil
	}
	return m.slices(out, rows, func(row lookback.Row) string { return m.categoryName(row.Key) })
}

// slices fills in the shares of rows and says which one leads.
func (m *moment) slices(out *Shown, rows []lookback.Row, name func(lookback.Row) string) error {
	kept, rest, err := lookback.Largest(rows, mostSlices)
	if err != nil {
		return err
	}
	if rest != nil {
		kept = append(slices.Clone(kept), *rest)
	}
	shares, err := lookback.Shares(kept, wholeShare)
	if err != nil {
		return err
	}
	for i, row := range kept {
		slice := Slice{ID: row.Key, Name: name(row), Value: Value{Kind: Amount, Money: row.Amount}}
		if rest != nil && i == len(kept)-1 {
			slice.ID, slice.Name, slice.Rest = "", "", true
		}
		if shares != nil {
			slice.Hundredths = int(shares[i])
		}
		out.Slices = append(out.Slices, slice)
	}
	if shares != nil {
		out.Says = Message{Kind: Leads, Name: out.Slices[0].Name, Value: Value{Kind: Percent, Hundredths: shares[0]}}
	}
	return nil
}

// fitting leaves out what does not belong to a chart of its kind.
func (c ChartOf) fitting() ChartOf {
	if c.Over != OfFigure {
		c.Formula = ""
	}
	if c.Over != Spending && c.Over != Income && c.Over != Left {
		c.CategoryID, c.Tag, c.FieldKey, c.FieldValue = "", "", "", ""
	}
	if c.FieldKey == "" {
		c.FieldValue = ""
	}
	return c
}
