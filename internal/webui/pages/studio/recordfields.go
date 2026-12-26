// SPDX-License-Identifier: MIT

package studio

import (
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The fields for a list and for a chart are the same for a tile and for a step of one, so they work on
// any record T that holds one.

// everyRecord are the records a list can hold, in the order they are offered.
var everyRecord = []studio.Listed{studio.Transactions, studio.Accounts, studio.Budgets, studio.Goals, studio.Bills, studio.Tasks, studio.Categories}

// partOf reads and writes a word of the part of a record that part leads to.
func partOf[T, P any](part func(*T) *P, read func(P) string, write func(*P, string)) (func(T) string, func(*T, string)) {
	return func(v T) string { return read(*part(&v)) }, func(v *T, text string) { write(part(v), text) }
}

// narrowing are the fields that leave records out of a list. of says which records it holds, or nothing
// when it holds none and the fields mean nothing.
func narrowing[T any](model *validate.TypedForm[T], at string, form studio.Form, of func(T) studio.Listed, list func(*T) *studio.List) []widgets.FormField[T] {
	fits := func(kinds ...studio.Listed) func(*rx.Track, func(string) string) bool {
		return func(t *rx.Track, _ func(string) string) bool { return !slices.Contains(kinds, of(model.Value(t))) }
	}
	draft := model.Peek()
	now := *list(&draft)
	field := func(name, label string, hidden func(*rx.Track, func(string) string) bool, options []kit.Option, read func(studio.List) string, write func(*studio.List, string)) widgets.FormField[T] {
		get, set := partOf(list, read, write)
		return design.ChoiceInput(model, widgets.Field{Name: at + name, Label: kit.Msg("web.studio.field." + label), Hidden: hidden}, get, set, options)
	}
	return []widgets.FormField[T]{
		field("only", "side", fits(studio.Transactions),
			append([]kit.Option{{Value: string(studio.Both), Label: kit.Msg("web.studio.side.both")}}, options("web.studio.side.", studio.Spent, studio.Earned)...),
			func(l studio.List) string { return string(l.Only) }, func(l *studio.List, v string) { l.Only = studio.Side(v) }),
		field("accountId", "account", fits(studio.Transactions, studio.Bills), choices("web.studio.any.account", now.AccountID, form.Accounts),
			func(l studio.List) string { return l.AccountID }, func(l *studio.List, v string) { l.AccountID = v }),
		field("categoryId", "category", fits(studio.Transactions, studio.Budgets), choices("web.studio.any.category", now.CategoryID, form.Categories),
			func(l studio.List) string { return l.CategoryID }, func(l *studio.List, v string) { l.CategoryID = v }),
		field("tag", "tag", fits(studio.Transactions), words("web.studio.any.tag", form.Tags),
			func(l studio.List) string { return l.Tag }, func(l *studio.List, v string) { l.Tag = v }),
		field("memberId", "member", fits(everyRecord...), choices("web.studio.any.member", now.MemberID, form.Members),
			func(l studio.List) string { return l.MemberID }, func(l *studio.List, v string) { l.MemberID = v }),
	}
}

// sorting are the fields for what comes first in a list and how long it is.
func sorting[T any](model *validate.TypedForm[T], at string, hidden func(*rx.Track, func(string) string) bool, list func(*T) *studio.List) []widgets.FormField[T] {
	draft := model.Peek()
	order, setOrder := partOf(list, func(l studio.List) string { return string(l.Order) }, func(l *studio.List, v string) { l.Order = studio.Order(v) })
	rows, setRows := partOf(list, func(l studio.List) string { return strconv.Itoa(l.Rows) }, func(l *studio.List, v string) { l.Rows, _ = strconv.Atoi(v) })
	return []widgets.FormField[T]{
		design.ChoiceInput(model, widgets.Field{Name: at + "order", Label: kit.Msg("web.studio.field.order"), Hidden: hidden, Kind: widgets.FieldSelect}, order, setOrder,
			append([]kit.Option{{Label: kit.Msg("web.studio.order.usual")}}, options("web.studio.order.", studio.Largest, studio.ByName, studio.Oldest)...)),
		design.ChoiceInput(model, widgets.Field{Name: at + "rows", Label: kit.Msg("web.studio.field.rows"), Hidden: hidden}, rows, setRows, numbers("web.studio.rows", list(&draft).Rows, 3, 5, 10)),
	}
}

// numbers offers these counts and the one that is chosen now, which can be any in a tile of an earlier
// version. Without it, opening and saving such a tile would change it.
func numbers(label string, now int, counts ...int) []kit.Option {
	if now > 0 && !slices.Contains(counts, now) {
		counts = append(counts, now)
		slices.Sort(counts)
	}
	out := make([]kit.Option, len(counts))
	for i, count := range counts {
		out[i] = kit.Option{Value: strconv.Itoa(count), Label: kit.Msg(label, i18n.Int("count", count))}
		if count == 1 {
			out[i].Label = kit.Msg(label + ".one")
		}
	}
	return out
}

// charting are the fields of a chart. is reports that there is one.
func charting[T any](model *validate.TypedForm[T], at string, form studio.Form, is func(T) bool, chart func(*T) *studio.ChartOf) []widgets.FormField[T] {
	over := func(kinds ...studio.ChartKind) func(*rx.Track, func(string) string) bool {
		return func(t *rx.Track, _ func(string) string) bool {
			now := model.Value(t)
			return !is(now) || !slices.Contains(kinds, chart(&now).Over)
		}
	}
	draft := model.Peek()
	now := *chart(&draft)
	field := func(name, label string, hidden func(*rx.Track, func(string) string) bool, options []kit.Option, read func(studio.ChartOf) string, write func(*studio.ChartOf, string)) widgets.FormField[T] {
		get, set := partOf(chart, read, write)
		if name == "over" {
			return alwaysChoiceInput(model, widgets.Field{Name: at + name, Label: kit.Msg("web.studio.field." + label), Hidden: hidden}, get, set, options)
		}
		return design.ChoiceInput(model, widgets.Field{Name: at + name, Label: kit.Msg("web.studio.field." + label), Hidden: hidden}, get, set, options)
	}
	formula, setFormula := partOf(chart, func(c studio.ChartOf) string { return c.Formula }, func(c *studio.ChartOf, v string) { c.Formula = v })
	everyChart := []studio.ChartKind{studio.NetWorth, studio.Flow, studio.Spending, studio.Income, studio.Left, studio.Shares, studio.OfFigure}
	return []widgets.FormField[T]{
		field("over", "over", over(everyChart...), options("web.studio.over.", everyChart...),
			func(c studio.ChartOf) string { return string(c.Over) }, func(c *studio.ChartOf, v string) { c.Over = studio.ChartKind(v) }),
		figureInput(model, widgets.Field{Name: at + "formula", Label: kit.Msg("web.studio.field.figure"), Hidden: over(studio.OfFigure)}, form, formula, setFormula),
		field("categoryId", "category", over(studio.Spending, studio.Income, studio.Left), choices("web.studio.any.category", now.CategoryID, form.Categories),
			func(c studio.ChartOf) string { return c.CategoryID }, func(c *studio.ChartOf, v string) { c.CategoryID = v }),
		field("tag", "tag", over(studio.Spending, studio.Income, studio.Left), words("web.studio.any.tag", form.Tags),
			func(c studio.ChartOf) string { return c.Tag }, func(c *studio.ChartOf, v string) { c.Tag = v }),
		field("months", "months", over(studio.NetWorth, studio.Flow, studio.Spending, studio.Income, studio.Left, studio.OfFigure), numbers("web.studio.months", now.Months, 6, 12, 24),
			func(c studio.ChartOf) string { return strconv.Itoa(c.Months) }, func(c *studio.ChartOf, v string) { c.Months, _ = strconv.Atoi(v) }),
	}
}
