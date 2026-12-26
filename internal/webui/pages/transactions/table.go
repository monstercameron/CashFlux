// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The facts of a row in a table, in the order of tableFacts.
const (
	dayFact = iota
	categoryFact
	accountFact
	memberFact
	balanceFact
)

var tableNoteStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("margin: 0; font-size: var(--fw-text-sm); color: var(--fw-fg-soft)"))
}}

// table is the list in a wide window: every transaction of these days in one table, which a press on a
// heading sorts. The kernel sorts, so that the order goes for all matches and not only for the rows on
// screen.
func (p *ledger) table(ctx context.Context, now shape, s rx.Getter[sheet]) h.Node {
	rows := func(t *rx.Track) []design.Row {
		s := s(t)
		if len(s.Groups) == 0 {
			return nil
		}
		return p.rows(ctx, s, s.Groups[0].Rows)
	}
	o := design.RecordTableOpts{
		Label: kit.Msg("web.transactions.title"), Rows: rows, Columns: tableColumns(now), Menus: now.edits,
		Selection: p.chosen, Keys: p.keys(), Pointed: p.pointed,
		Sort: func(t *rx.Track) widgets.TableSortState {
			view := s(t).look.view()
			return widgets.TableSortState{Column: string(view.Sort), Descending: view.Down}
		},
		OnSort: func(column string, down bool) {
			p.show(map[string]string{sortKey: sortWord(transactions.Sort(column), down), byKey: "", pageKey: ""})
		},
	}
	top := &h.ElRef{}
	usualNote := func(t *rx.Track) bool {
		now := s(t)
		if now.look.view().Sort != transactions.SortUsual || len(now.Groups) == 0 {
			return false
		}
		return slices.ContainsFunc(now.Groups[0].Rows, func(r transactions.Row) bool { return r.NoCategory })
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return h.If(usualNote, func(ctx context.Context) h.Node {
				return h.P(tableNoteStyle.Sheet(), kit.Msg("web.transactions.table.usual").Node(ctx))
			})
		},
		func(ctx context.Context) h.Node { return h.Div(h.Ref(top), design.RecordTable(ctx, o)) },
		func(ctx context.Context) h.Node { return p.pager(ctx, s, top) },
		func(ctx context.Context) h.Node { return p.elsewhere(ctx, s) },
		func(ctx context.Context) h.Node {
			if p.chosen == nil {
				return h.Fragment()
			}
			return design.SelectionBar(ctx, p.chosen, p.bulk(ctx))
		},
	}})
}

// tableColumns are the columns with something in them.
func tableColumns(now shape) []design.RecordColumn {
	column := func(id transactions.Sort, fact int) design.RecordColumn {
		return design.RecordColumn{ID: string(id), Title: kit.Msg("web.transactions.head." + string(id)), Fact: fact, Sorts: true}
	}
	payee, category, amount := column(transactions.SortPayee, 0), column(transactions.SortCategory, categoryFact), column(transactions.SortAmount, 0)
	payee.Part, category.Buttons, amount.Part = design.NamePart, true, design.FigurePart
	out := []design.RecordColumn{column(transactions.SortDay, dayFact), payee, category}
	if !now.oneAccount {
		out = append(out, column(transactions.SortAccount, accountFact))
	}
	if now.forSome {
		out = append(out, column(transactions.SortMember, memberFact))
	}
	out = append(out, amount)
	if now.balances {
		out = append(out, design.RecordColumn{ID: "balance", Title: kit.Msg("web.transactions.head.balance"), Fact: balanceFact, Numeric: true})
	}
	return out
}

// refile is where the category of a row is changed: the parts of a split, or the drawer to choose one. A
// transfer has none.
func (p *ledger) refile(row transactions.Row) string {
	switch {
	case row.Parts > 0:
		return p.addressWith(panel{splitVerb, row.ID})
	case payment(row) && row.Category != "":
		return p.addressWith(panel{fileVerb, row.ID})
	}
	return ""
}

// tableFacts are the facts of a row under the headings of the table, which say what each of them is.
func (p *ledger) tableFacts(ctx context.Context, s sheet, row transactions.Row) []design.Fact {
	out := make([]design.Fact, balanceFact+1)
	out[dayFact].Text = capital(design.DayAlone(ctx, row.Day, s.Today))
	out[categoryFact].Text, out[accountFact].Text = categoryOf(ctx, row), row.Account
	out[categoryFact].Sign = iconOf(row)
	if s.CanEdit {
		out[categoryFact].Href = p.refile(row)
		out[categoryFact].Label = i18n.T(ctx, "web.transactions.refile", i18n.Str("category", out[categoryFact].Text), i18n.Str("payee", titleOf(ctx, row)))
	}
	if row.ForOthers {
		out[memberFact].Text = listOf(ctx, row.Members)
	}
	if row.Balance != nil {
		out[balanceFact].Text = design.AmountText(*row.Balance)
	}
	return out
}
