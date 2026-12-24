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
)

// The id of a part is that of the line it is a part of, partMark, and its own. itself is what belongs
// to a category and to none of its subcategories.
const (
	partMark = "/"
	itself   = "."
)

// A name can have a partMark in it, so ids are written without.
var (
	escaped   = strings.NewReplacer("%", "%25", partMark, "%2f")
	unescaped = strings.NewReplacer("%25", "%", "%2f", partMark)
)

// subject is what a condition is about.
type subject int

const (
	aboutOther subject = iota
	aboutShop
	aboutMember
	aboutTag
	aboutCategory
	aboutItself
)

// condition is something that has to hold for what counts toward a line: its splitter gives it key.
type condition struct {
	splitter
	about subject
	key   string
}

func (c condition) named() Line { return c.line(c.key) }

// asked is a line that somebody wants to look into.
type asked struct {
	id   string
	side lookback.Side
	// all are its conditions, at least one. What counts toward the line meets every one of them.
	all []condition
	// parts splits the line further. It is empty when there is nothing left to split by.
	parts   splitter
	partsBy PartsBy
}

func (a asked) last() condition { return a.all[len(a.all)-1] }

func (a asked) has(what subject) bool {
	return slices.ContainsFunc(a.all, func(c condition) bool { return c.about == what })
}

// ask finds out what a line id means.
func (f *facts) ask(lineID string) (asked, error) {
	written := strings.Split(lineID, partMark)
	first, side, ok := f.line(unescaped.Replace(written[0]))
	out := asked{id: lineID, side: side, all: []condition{first}}
	for _, part := range written[1:] {
		if !ok {
			break
		}
		var next condition
		next, ok = f.part(out, part)
		out.all = append(out.all, next)
	}
	if !ok {
		return asked{}, fmt.Errorf("%w (line %q)", kernel.ErrNotFound, lineID)
	}
	f.divide(&out)
	return out, nil
}

// line reads the id of a line that is no part of another. It is false when it names nothing.
func (f *facts) line(id string) (condition, lookback.Side, bool) {
	kind, key, _ := strings.Cut(id, ":")
	switch kind += ":"; {
	case id == FeesID:
		return condition{splitter: f.charges(), key: FeesID}, lookback.Out, true
	case id == severalID:
		return condition{splitter: f.byTag(), key: severalID}, lookback.Out, true
	case !strings.HasPrefix(id, kind):
	case kind == shopID:
		return f.shopped(key), lookback.Out, true
	case kind == tagID:
		return condition{f.byTag(), aboutTag, key}, lookback.Out, true
	case kind == memberID:
		_, known := f.member[key]
		return condition{f.byMember(), aboutMember, key}, lookback.Out, known || key == ""
	case kind == classID:
		return condition{splitter: f.byClass(), key: key}, lookback.Out, key == "" || classKind(key) != NoValue
	case kind == FieldPrefix:
		field, value, _ := strings.Cut(key, ":")
		_, known := f.way(By(FieldPrefix + field))
		return condition{splitter: f.byField(field), key: value}, lookback.Out, known
	}
	side := lookback.Out
	id, income := strings.CutPrefix(id, incomeID)
	if income {
		side = lookback.In
	}
	out, ok := f.categorized(id, side)
	return out, side, ok
}

// part reads what follows the id of a line. It is false when it names nothing, or no part of that line.
func (f *facts) part(of asked, written string) (condition, bool) {
	last := of.last()
	if written == itself {
		return f.itself(last.key), last.about == aboutCategory && last.key != ""
	}
	id := unescaped.Replace(written)
	if shop, ok := strings.CutPrefix(id, shopID); ok {
		return f.shopped(shop), of.has(aboutCategory) && !of.has(aboutShop)
	}
	out, ok := f.categorized(id, of.side)
	return out, ok && !of.has(aboutCategory)
}

func (f *facts) shopped(key string) condition {
	return condition{f.splitter(ByShop, lookback.Out), aboutShop, key}
}

// categorized is a category with those below it, or None.
func (f *facts) categorized(id string, side lookback.Side) (condition, bool) {
	if id == None {
		return condition{f.byCategory(side), aboutCategory, ""}, true
	}
	if _, known := f.category[id]; !known {
		return condition{}, false
	}
	if f.root(id) == id {
		return condition{f.byCategory(side), aboutCategory, id}, true // the very list of the page
	}
	return condition{f.oneCategory(id, side, func(categoryID string) bool {
		_, inside := f.under(id, categoryID)
		return inside
	}), aboutCategory, id}, true
}

// itself is a category without those below it.
func (f *facts) itself(id string) condition {
	return condition{f.oneCategory(id, lookback.Out, func(categoryID string) bool { return categoryID == id }), aboutItself, id}
}

// oneCategory has one line for a category, and one with an empty key for everything else.
func (f *facts) oneCategory(id string, side lookback.Side, belongs func(categoryID string) bool) splitter {
	return splitter{
		by: lookback.ByCategory(func(categoryID string) string {
			if belongs(categoryID) {
				return id
			}
			return ""
		}),
		line: func(key string) Line {
			if key == "" {
				return Line{}
			}
			return f.categoryLine(side, id)
		},
	}
}

// divide says how to split a line into its parts, and which ids they have.
func (f *facts) divide(a *asked) {
	last := a.last()
	below := func(c domain.Category) bool { return c.ParentID == last.key }
	switch {
	case last.about == aboutCategory && last.key != "" && slices.ContainsFunc(f.categories, below):
		a.partsBy = Subcategories
		// A subcategory takes the place of its category in the id.
		start := strings.LastIndex(a.id, partMark) + 1
		a.parts = splitter{
			by: lookback.ByCategory(func(categoryID string) string {
				child, _ := f.under(last.key, categoryID)
				return child
			}),
			line: func(key string) Line {
				if key == last.key {
					return Line{ID: a.id + partMark + itself, Name: f.category[key].Name}
				}
				out := f.categoryLine(a.side, key)
				out.ID = a.id[:start] + out.ID
				return out
			},
		}
		return
	case !a.has(aboutCategory):
		a.partsBy, a.parts = Categories, f.byCategory(a.side)
	case !a.has(aboutShop):
		a.partsBy, a.parts = Shops, f.splitter(ByShop, a.side)
	default:
		return
	}
	plain := a.parts.line
	a.parts.line = func(key string) Line {
		out := plain(key)
		out.ID = a.id + partMark + out.ID
		return out
	}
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
// of a payment stay those of the first condition, so that the rows add up to the line.
func (a asked) within(by lookback.By) lookback.By {
	return func(t domain.Transaction, line counted.Line) []lookback.Part {
		others := func(c condition) bool { return c.by(t, line)[0].Key != c.key }
		parts := a.all[0].by(t, line)
		for i, part := range parts {
			if part.Key != a.all[0].key || slices.ContainsFunc(a.all[1:], others) {
				parts[i].Key = outsideMark
				continue
			}
			parts[i].Key = insideMark + by(t, line)[0].Key
		}
		return parts
	}
}
