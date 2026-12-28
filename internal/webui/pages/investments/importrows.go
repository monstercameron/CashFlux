// SPDX-License-Identifier: MIT

package investments

import (
	"cmp"
	"context"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// groups are what the import would do, the changes first and what stays as it is last.
func (a *importing) groups(ctx context.Context, seen investments.ImportPreview) []design.Group {
	var out []design.Group
	add := func(id string, rows []design.Row) {
		if len(rows) > 0 {
			out = append(out, design.Group{ID: id, Title: i18n.T(ctx, "web.investments.check."+id), Rows: rows})
		}
	}
	rowsOf := func(list []investments.ImportRow, row func(context.Context, investments.ImportRow) design.Row) []design.Row {
		rows := make([]design.Row, len(list))
		for i, item := range list {
			rows[i] = row(ctx, item)
		}
		return rows
	}
	add("new", rowsOf(seen.New, a.comes))
	add("changed", rowsOf(seen.Changed, a.changes))
	add("missing", rowsOf(seen.Missing, a.lacks))
	left := make([]design.Row, len(seen.LeftOut))
	for i, skipped := range seen.LeftOut {
		left[i] = a.skipped(ctx, skipped)
	}
	add("leftOut", left)
	add("same", rowsOf(seen.Same, stays))
	return out
}

func rowID(r investments.ImportRow) string {
	return cmp.Or(r.HoldingID, "line-"+strconv.Itoa(r.Line))
}

// is writes what a file or the household says about a holding.
func is(ctx context.Context, a investments.Amounts) []design.Fact {
	facts := []design.Fact{{Text: many(ctx, "web.investments.check.held", a.Shares, investments.NoUnit)}}
	if a.Price != nil {
		facts = append(facts, design.Fact{Text: i18n.T(ctx, "web.investments.check.price", i18n.Str("price", price(*a.Price)))})
	}
	if a.Cost != nil {
		facts = append(facts, design.Fact{Text: i18n.T(ctx, "web.investments.check.cost", i18n.Str("amount", exact(*a.Cost)))})
	}
	if a.Class != investments.Unsorted {
		facts = append(facts, design.Fact{Text: i18n.T(ctx, classKey(a.Class))})
	}
	return facts
}

func (a *importing) comes(ctx context.Context, r investments.ImportRow) design.Row {
	return design.Row{ID: rowID(r), Title: cmp.Or(r.Name, r.Ticker), Facts: is(ctx, *r.After), Menu: a.leave(r)}
}

func stays(ctx context.Context, r investments.ImportRow) design.Row {
	return design.Row{ID: rowID(r), Title: cmp.Or(r.Name, r.Ticker), Facts: is(ctx, *r.After)}
}

func (a *importing) changes(ctx context.Context, r investments.ImportRow) design.Row {
	out := design.Row{ID: rowID(r), Title: cmp.Or(r.Name, r.Ticker), Menu: a.leave(r)}
	becomes := func(before, after string) {
		if before != after {
			out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.investments.check.becomes", i18n.Str("before", before), i18n.Str("after", after))})
		}
	}
	becomes(many(ctx, "web.investments.check.held", r.Before.Shares, investments.NoUnit), many(ctx, "web.investments.check.held", r.After.Shares, investments.NoUnit))
	unknown := i18n.T(ctx, "web.investments.fact.unknown")
	priceOf := func(a *investments.Amounts) string {
		if a.Price == nil {
			return unknown
		}
		return price(*a.Price)
	}
	costOf := func(a *investments.Amounts) string {
		if a.Cost == nil {
			return i18n.T(ctx, "web.investments.check.cost.unknown")
		}
		return i18n.T(ctx, "web.investments.check.cost", i18n.Str("amount", exact(*a.Cost)))
	}
	becomes(priceOf(r.Before), priceOf(r.After))
	becomes(costOf(r.Before), costOf(r.After))
	becomes(i18n.T(ctx, classKey(r.Before.Class)), i18n.T(ctx, classKey(r.After.Class)))
	text := func(s string) string { return cmp.Or(s, unknown) }
	for _, told := range [][2]string{{r.Before.Name, r.After.Name}, {r.Before.Ticker, r.After.Ticker}, {r.Before.Industry, r.After.Industry}, {r.Before.Region, r.After.Region}} {
		becomes(text(told[0]), text(told[1]))
	}
	if r.Fewer != 0 {
		out.Note, out.NoteTone = i18n.T(ctx, "web.investments.check.fewer", i18n.Str("shares", howMany(ctx, r.Fewer, investments.NoUnit))), design.Watch
	}
	if r.Split {
		// The question whether it was one, answered with yes until somebody says no.
		out.Note = i18n.T(ctx, "web.investments.check.split")
		out.Switch = &design.Switch{
			On: !slices.Contains(a.file.Peek().NotSplitIDs, r.HoldingID), Label: i18n.T(ctx, "web.investments.check.split.yes", nameOf(r.Name, r.Ticker)),
			Set: func(split bool) {
				a.change(func(file *investments.Import) {
					file.NotSplitIDs = slices.DeleteFunc(file.NotSplitIDs, func(id string) bool { return id == r.HoldingID })
					if !split {
						file.NotSplitIDs = append(file.NotSplitIDs, r.HoldingID)
					}
				})
			},
		}
	}
	return out
}

// lacks is a holding that is not in the file. That is no reason to delete it, so somebody has to say
// that it is gone.
func (a *importing) lacks(ctx context.Context, r investments.ImportRow) design.Row {
	return design.Row{
		ID: rowID(r), Title: cmp.Or(r.Name, r.Ticker), Facts: is(ctx, *r.Before),
		Switch: &design.Switch{
			On: slices.Contains(a.file.Peek().GoneIDs, r.HoldingID), Label: i18n.T(ctx, "web.investments.check.gone", nameOf(r.Name, r.Ticker)),
			Set: func(gone bool) {
				a.change(func(file *investments.Import) {
					file.GoneIDs = slices.DeleteFunc(file.GoneIDs, func(id string) bool { return id == r.HoldingID })
					if gone {
						file.GoneIDs = append(file.GoneIDs, r.HoldingID)
					}
				})
			},
		},
	}
}

func (a *importing) leave(r investments.ImportRow) []widgets.MenuEntry {
	return []widgets.MenuEntry{{ID: "leave", Label: kit.Msg("web.investments.check.skip"), OnSelect: func() {
		a.change(func(file *investments.Import) {
			file.LeaveOut = append(file.LeaveOut, append([]int{r.Line}, r.Lines...)...)
		})
	}}}
}

func (a *importing) skipped(ctx context.Context, s investments.SkippedLine) design.Row {
	number := i18n.Str("line", strconv.Itoa(s.Line))
	out := design.Row{ID: "left-" + strconv.Itoa(s.Line), Title: cmp.Or(s.Name, i18n.T(ctx, "web.investments.check.line", number)), Detail: i18n.T(ctx, "web.investments.why."+string(s.Reason), i18n.Str("text", s.Text))}
	if s.Reason == investments.ByChoice {
		out.Menu = []widgets.MenuEntry{{ID: "take", Label: kit.Msg("web.investments.check.take"), OnSelect: func() {
			a.change(func(file *investments.Import) {
				file.LeaveOut = slices.DeleteFunc(file.LeaveOut, func(line int) bool { return line == s.Line })
			})
		}}}
	}
	return out
}
