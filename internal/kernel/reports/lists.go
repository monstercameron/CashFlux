// SPDX-License-Identifier: MIT

package reports

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The prefixes of the ids of lines. A category has its bare id.
const (
	shopID     = "shop:"
	memberID   = "member:"
	tagID      = "tag:"
	classID    = "class:"
	incomeID   = "in:"
	severalID  = "tags:several"
	mostChosen = 50 // lines of ByPayment
)

// splitter splits what counts into the lines of a list.
type splitter struct {
	by lookback.By
	// line returns the line of a key without its figures.
	line func(key string) Line
	// single means that every line happens only once, so that there is nothing to compare it with.
	single bool
}

// splitters returns how to split by a way. By the time line is asked for a key, by has seen it.
func (f *facts) splitter(by By, side lookback.Side) splitter {
	switch by {
	case ByShop:
		return f.named(shopID, func(t domain.Transaction, _ counted.Line) string { return f.shop(t) })
	case ByTag:
		return f.byTag()
	case ByMember:
		return f.byMember()
	case ByClass:
		return f.byClass()
	case ByPayment:
		return f.byPayment()
	case ByCategory:
		return f.byCategory(side)
	default:
		return f.byField(strings.TrimPrefix(string(by), FieldPrefix))
	}
}

// named splits by a name without regard to case, and shows it the way it was written first.
func (f *facts) named(prefix string, name func(domain.Transaction, counted.Line) string) splitter {
	names := map[string]string{}
	return splitter{
		by: lookback.Whole(func(t domain.Transaction, line counted.Line) string {
			written := strings.TrimSpace(name(t, line))
			key := strings.ToLower(written)
			if _, known := names[key]; !known {
				names[key] = written
			}
			return key
		}),
		line: func(key string) Line {
			out := Line{ID: escaped.Replace(prefix + key), Name: cmp.Or(names[key], key)}
			if key == "" {
				out.Kind = NoValue
			}
			return out
		},
	}
}

func (f *facts) byTag() splitter {
	tag := lookback.ByTag()
	out := f.named(tagID, func(t domain.Transaction, line counted.Line) string {
		return strings.ReplaceAll(tag(t, line)[0].Key, lookback.SeveralTags, severalID)
	})
	plain := out.line
	out.line = func(key string) Line {
		if key == severalID {
			return Line{ID: severalID, Kind: SeveralTags}
		}
		return plain(key)
	}
	return out
}

func (f *facts) byMember() splitter {
	person := lookback.ByPerson(f.account, nil)
	return splitter{
		by: func(t domain.Transaction, line counted.Line) []lookback.Part {
			parts := person(t, line)
			for i, part := range parts {
				if _, known := f.member[part.Key]; !known {
					parts[i].Key = ""
				}
			}
			return parts
		},
		line: func(key string) Line {
			if key == "" {
				return Line{ID: memberID, Kind: NoValue}
			}
			return Line{ID: memberID + escaped.Replace(key), Name: f.member[key].Name}
		},
	}
}

func (f *facts) byClass() splitter {
	return splitter{
		by: lookback.Whole(func(_ domain.Transaction, line counted.Line) string {
			category, known := f.category[line.CategoryID]
			if !known {
				return ""
			}
			return string(category.ClassOf())
		}),
		line: func(key string) Line { return Line{ID: classID + key, Kind: classKind(key)} },
	}
}

func classKind(key string) LineKind {
	switch domain.CategoryClass(key) {
	case domain.ClassFixed:
		return Bills
	case domain.ClassNonMonthly:
		return NowAndThen
	case domain.ClassFlex:
		return Everyday
	}
	return NoValue
}

func (f *facts) byPayment() splitter {
	paid := map[string]domain.Transaction{}
	return splitter{
		single: true,
		by: lookback.Whole(func(t domain.Transaction, _ counted.Line) string {
			paid[t.ID] = t
			return t.ID
		}),
		line: func(key string) Line {
			t := paid[key]
			return Line{Name: f.shop(t), TransactionID: t.ID, Day: day(t), Account: f.account[t.AccountID].Name}
		},
	}
}

func (f *facts) byCategory(side lookback.Side) splitter {
	return splitter{
		by:   lookback.ByCategory(f.root),
		line: func(key string) Line { return f.categoryLine(side, key) },
	}
}

func (f *facts) categoryLine(side lookback.Side, id string) Line {
	prefix := ""
	if side == lookback.In {
		prefix = incomeID
	}
	if id == "" {
		return Line{ID: prefix + None, Kind: NoValue}
	}
	return Line{ID: prefix + escaped.Replace(id), Name: f.category[id].Name}
}

func (f *facts) byField(key string) splitter {
	out := f.named(FieldPrefix+key+":", func(t domain.Transaction, _ counted.Line) string { return written(t.Custom[key]) })
	if !slices.ContainsFunc(f.fields, func(d customfields.Def) bool { return d.Key == key && d.Type == customfields.TypeBool }) {
		return out
	}
	plain := out.line
	out.line = func(value string) Line {
		line := plain(value)
		if kind := LineKind(value); kind == Yes || kind == No {
			line.Kind, line.Name = kind, ""
		}
		return line
	}
	return out
}

// written returns the value of a field of the household's own as text.
func written(value any) string {
	switch value := value.(type) {
	case nil:
		return ""
	case bool:
		if value {
			return string(Yes)
		}
		return string(No)
	case string:
		return strings.Join(strings.Fields(value), " ")
	case float64: // float: a number of the household's own, which is no amount
		return strconv.FormatFloat(value, 'f', -1, 64)
	case json.Number:
		return value.String()
	default:
		return fmt.Sprint(value)
	}
}

// went lists what went out by the way of the view.
func (r *report) went() (List, error) {
	if r.view.By == ByCategory && !r.view.MostChanged && r.hasCats {
		return cloneList(r.cats), nil
	}
	return r.list(lookback.Out, r.view.By, r.view.MostChanged)
}

// list lists one side by a way.
func (r *report) list(side lookback.Side, by By, mostChanged bool) (List, error) {
	out, err := r.lines(side, r.splitter(by, side), mostChanged)
	if err == nil && by == ByPayment {
		out.Lines, err = r.largest(out.Lines, mostChosen)
	}
	return out, err
}

func (r *report) lines(side lookback.Side, split splitter, mostChanged bool) (List, error) {
	now, before, compared, err := r.rows(side, split)
	if err != nil {
		return List{}, err
	}
	return r.compare(now, before, split.line, compared, compared && mostChanged)
}

// rows returns the rows of the time and, when there is something to compare with, those of the one before.
func (r *report) rows(side lookback.Side, split splitter) (now, before []lookback.Row, compared bool, err error) {
	if now, err = r.book.Rows(r.span.period(), side, split.by); err != nil {
		return nil, nil, false, err
	}
	if compared = r.before != nil && !split.single; compared {
		before, err = r.book.Rows(r.before.period(), side, split.by)
	}
	return now, before, compared, err
}

// compare makes lines of the rows of a time and of the one before.
func (r *report) compare(now, before []lookback.Row, line func(string) Line, compared, mostChanged bool) (List, error) {
	changes, err := lookback.Changes(now, before)
	if err != nil {
		return List{}, err
	}
	changes = slices.DeleteFunc(changes, func(c lookback.Change) bool {
		return c.Amount.IsZero() && (c.NoRate != "" || c.Before.IsZero())
	})
	if mostChanged {
		lookback.SortByChange(changes)
	} else {
		// What fell to nothing follows what is there now, and what has no exchange rate comes after both.
		slices.SortStableFunc(changes, func(a, b lookback.Change) int { return cmp.Compare(a.NoRate, b.NoRate) })
	}
	out := List{Total: kernel.Total{Amount: r.zero(), Missing: lookback.Currencies(now)}}
	rows := make([]lookback.Row, len(changes))
	for i, change := range changes {
		rows[i] = change.Row
		if change.NoRate != "" {
			out.Lines = append(out.Lines, Line{Kind: NoRate, Amount: change.Amount})
			continue
		}
		next := line(change.Key)
		next.Amount = change.Amount
		if compared {
			if next.Change, err = r.change(change.Before, change.Amount, change.New); err != nil {
				return List{}, err
			}
		}
		if out.Total.Amount, err = out.Total.Amount.Add(change.Amount); err != nil {
			return List{}, fmt.Errorf("reports: total of a list: %w", err)
		}
		out.Lines = append(out.Lines, next)
	}
	percents, err := lookback.Shares(rows, 100)
	if err != nil {
		return List{}, err
	}
	for i, percent := range percents {
		if rows[i].NoRate == "" {
			whole := int(percent)
			out.Lines[i].Percent = &whole
		}
	}
	return out, nil
}

// change says how an amount compares with an earlier one.
func (r *report) change(before, now money.Money, isNew bool) (*Change, error) {
	by, err := now.Sub(before)
	if err != nil {
		return nil, fmt.Errorf("reports: change: %w", err)
	}
	out := &Change{Way: More}
	if by.IsNegative() {
		out.Way = Less
	}
	if out.By, err = by.AbsChecked(); err != nil {
		return nil, fmt.Errorf("reports: change: %w", err)
	}
	switch {
	case isNew:
		out.Way = Fresh
	case out.By.Amount < r.rates.TwoDecimals.Whole(now.Currency):
		out.Way = Same
	}
	return out, nil
}

// largest keeps the first most lines, and joins the others into one. Those without an exchange rate
// stay as they are, at the end.
func (r *report) largest(lines []Line, most int) ([]Line, error) {
	rated := slices.IndexFunc(lines, func(l Line) bool { return l.Kind == NoRate })
	if rated < 0 {
		rated = len(lines)
	}
	if rated <= most {
		return lines, nil
	}
	others := Line{Kind: Others, Amount: money.Zero(lines[0].Amount.Currency)}
	for _, line := range lines[most:rated] {
		var err error
		if others.Amount, err = others.Amount.Add(line.Amount); err != nil {
			return nil, fmt.Errorf("reports: the others: %w", err)
		}
		if line.Percent != nil {
			if others.Percent == nil {
				others.Percent = new(int)
			}
			*others.Percent += *line.Percent
		}
	}
	return slices.Concat(lines[:most], []Line{others}, lines[rated:]), nil
}

// way finds a way to list. It is false when there is none like it.
func (f *facts) way(by By) (Way, bool) {
	switch by {
	case ByCategory, ByShop, ByMember, ByTag, ByClass, ByPayment:
		return Way{By: by}, true
	}
	key, isField := strings.CutPrefix(string(by), FieldPrefix)
	for _, field := range f.fields {
		if isField && field.Key == key {
			return Way{By: by, Name: field.Label}, true
		}
	}
	return Way{}, false
}

// ways returns the ways that make sense for what went out in this time, and the one of the view.
func (r *report) ways() []Way {
	tagged, classed, filled := false, false, map[string]bool{}
	_ = r.book.Visit(r.span.period(), lookback.Out, func(entry lookback.Entry) error {
		t := entry.Transaction
		tagged = tagged || slices.ContainsFunc(domain.PersonTags(t.Tags), func(tag string) bool { return strings.TrimSpace(tag) != "" })
		for _, line := range entry.Lines {
			category, known := r.category[line.CategoryID]
			classed = classed || known && category.ClassOf() != domain.ClassFlex
		}
		for _, field := range r.fields {
			filled[field.Key] = filled[field.Key] || written(t.Custom[field.Key]) != ""
		}
		return nil
	})
	fits := map[By]bool{ByCategory: true, ByShop: true, ByMember: len(r.members) > 1, ByTag: tagged, ByClass: classed, ByPayment: true}
	order := []By{ByCategory, ByShop, ByMember, ByTag, ByClass, ByPayment}
	for _, field := range r.fields {
		by := By(FieldPrefix + field.Key)
		fits[by] = filled[field.Key]
		order = append(order, by)
	}
	var out []Way
	for _, by := range order {
		if way, _ := r.way(by); fits[by] || by == r.view.By {
			out = append(out, way)
		}
	}
	return out
}
