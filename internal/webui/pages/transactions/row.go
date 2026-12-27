// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func (p *ledger) rows(ctx context.Context, s sheet, rows []transactions.Row) []design.Row {
	return p.rowsWith(ctx, s, rows, p.rowLinkers(s.look.table()))
}

func (p *ledger) rowsWith(ctx context.Context, s sheet, rows []transactions.Row, links rowLinkers) []design.Row {
	out := make([]design.Row, len(rows))
	for i, row := range rows {
		out[i] = p.row(ctx, s, row, links)
	}
	return out
}

func (p *ledger) row(ctx context.Context, s sheet, row transactions.Row, links rowLinkers) design.Row {
	out := design.Row{
		ID: row.ID, Part: design.PartOfDay(row.Day), Title: titleOf(ctx, row), Href: links.open.of(row.ID),
		Facts: p.facts(ctx, s, row, links), Note: note(ctx, s, row), Total: &kernel.Total{Amount: row.Amount},
	}
	out.Signed = row.Flow != transactions.Moved || s.aboutAccount()
	if row.Flow == transactions.In {
		out.Tone = design.Good
	}
	if between(s, row) && !s.look.table() {
		// Money that only changed its place is not spent: it says from where to where, and no sign.
		// A table has a column for each of the two.
		from, to := row.Account, row.Other
		if row.Arrives {
			from, to = row.Other, row.Account
		}
		out.Title = i18n.T(ctx, "web.transactions.between", i18n.Str("from", from), i18n.Str("to", to))
		out.Total, out.Reading = nil, i18n.T(ctx, "web.transactions.moved", i18n.Str("amount", design.FullAmount(row.Amount.Abs())))
	}
	switch row.Mark {
	case transactions.MarkTwice, transactions.MarkUnpaired, transactions.MarkHigh, transactions.MarkUneven:
		out.NoteTone = design.Watch
	}
	if out.Note == "" && row.NoCategory {
		out.Note, out.NoteTone = i18n.T(ctx, "web.transactions.note.category"), design.Watch
	}
	if s.CanEdit {
		out.Actions, out.Menu = p.filingActions(ctx, row), p.menu(ctx, row)
	}
	return out
}

// between reports that a row is a transfer seen from neither side. The kernel lists the side the money left.
func between(s sheet, row transactions.Row) bool {
	return row.Flow == transactions.Moved && row.Account != "" && row.Other != "" && !s.aboutAccount()
}

// aboutAccount reports that the list is one account's, where a transfer has a direction.
func (s sheet) aboutAccount() bool {
	return s.About != nil && s.About.Kind == transactions.AboutAccount
}

// titleOf says who was paid, or where money moved.
func titleOf(ctx context.Context, row transactions.Row) string {
	switch {
	case row.Flow == transactions.Moved && row.Other != "":
		key := "web.transactions.to"
		if row.Arrives {
			key = "web.transactions.from"
		}
		return i18n.T(ctx, key, i18n.Str("account", row.Other))
	case row.Payee != "":
		return row.Payee
	case row.Flow == transactions.Moved:
		return i18n.T(ctx, "web.transactions.transfer")
	case row.Flow == transactions.Correction:
		return i18n.T(ctx, "web.transactions.correction")
	}
	return i18n.T(ctx, "web.transactions.unnamed")
}

// facts are what sets one transaction apart from the others. What the heading or the filter says for
// all of them is left out. In a wide list they are columns, so every row of a sheet has the same ones
// in the same order, and one that says nothing here is empty.
//
// A transfer names both accounts in its title and is spent on nothing and for nobody. It leaves those
// columns to its title, which is a long one.
func (p *ledger) facts(ctx context.Context, s sheet, row transactions.Row, links rowLinkers) []design.Fact {
	var out []design.Fact
	add := func(says bool, text func() string) {
		fact := design.Fact{}
		if says {
			fact.Text = text()
		}
		out = append(out, fact)
	}
	if s.look.table() {
		return p.tableFacts(ctx, s, row, links)
	}
	by, transfer := s.look.by, row.Flow == transactions.Moved && row.Other != ""
	if by != transactions.ByDay || s.look.flat() {
		add(true, func() string { return capital(design.DayAlone(ctx, row.Day, s.Today)) })
	}
	if by != transactions.ByCategory {
		add(!transfer, func() string { return categoryOf(ctx, row) })
		out[len(out)-1].Sign = iconOf(row)
	}
	if by != transactions.ByAccount && !s.aboutAccount() {
		add(!transfer, func() string { return row.Account })
	}
	if s.forSome {
		add(row.ForOthers && !transfer, func() string { return i18n.T(ctx, "web.transactions.for", i18n.Str("name", listOf(ctx, row.Members))) })
	}
	if s.Balances {
		add(row.Balance != nil, func() string {
			return i18n.T(ctx, "web.transactions.after", i18n.Str("balance", design.AmountText(*row.Balance)))
		})
	}
	return out
}

// namesSome reports that at least one row has to say whom it is for.
func namesSome(page transactions.Page) bool {
	return page.Members && slices.ContainsFunc(page.Groups, func(g transactions.Group) bool {
		return slices.ContainsFunc(g.Rows, func(r transactions.Row) bool { return r.ForOthers })
	})
}

// iconOf is the glyph for what categoryOf says, which only a category has.
func iconOf(row transactions.Row) string {
	if row.Flow == transactions.Moved {
		return ""
	}
	return row.CategoryIcon
}

func categoryOf(ctx context.Context, row transactions.Row) string {
	switch {
	case row.Parts > 0:
		return plural(ctx, "web.transactions.parts", row.Parts)
	case row.Flow == transactions.Moved && row.Other != "":
		return i18n.T(ctx, "web.transactions.transfer")
	}
	return row.Category
}

// note is the one thing a row says about itself besides its facts.
func note(ctx context.Context, s sheet, row transactions.Row) string {
	key := "web.transactions.note." + string(row.Mark)
	switch row.Mark {
	case transactions.NoMark:
		return ""
	case transactions.MarkLater:
		// By day they stand under one heading, and nothing else says when.
		if s.look.layout == listing && s.look.by == transactions.ByDay && !s.look.flat() {
			return i18n.T(ctx, key+".day", i18n.Str("day", capital(design.Day(ctx, row.Day, s.Today))))
		}
	case transactions.MarkPart:
		if row.Of == nil {
			return ""
		}
		return i18n.T(ctx, key, i18n.Str("amount", design.AmountText(row.Of.Abs())))
	case transactions.MarkUneven:
		return unevenBy(ctx, row.Loose, row.Excess)
	case transactions.MarkBack:
		if row.Back == nil {
			return ""
		}
		if row.Flow == transactions.In {
			key += ".in"
		}
		return i18n.T(ctx, key, i18n.Str("amount", design.AmountText(*row.Back)))
	case transactions.MarkHigh:
		return i18n.T(ctx, key, i18n.Int("count", row.Times))
	case transactions.MarkFound:
		return i18n.T(ctx, key, i18n.Str("text", row.Matched))
	}
	return i18n.T(ctx, key)
}

// unevenBy says by how much the parts of a split miss the whole, or nothing when they add up.
func unevenBy(ctx context.Context, loose, excess *money.Money) string {
	switch {
	case loose != nil:
		return i18n.T(ctx, "web.transactions.note.short", i18n.Str("amount", design.FullAmount(*loose)))
	case excess != nil:
		return i18n.T(ctx, "web.transactions.note.over", i18n.Str("amount", design.FullAmount(*excess)))
	}
	return ""
}

// evening opens the parts of a split that do not add up. When something is missing, the form has a line
// for it already.
func (p *ledger) evening(id string, loose, excess *money.Money) (widgets.Action, bool) {
	label := "web.transactions.do.rest"
	if excess != nil {
		label = "web.transactions.do.parts"
	}
	return widgets.Action{ID: "even", Label: kit.Msg(label), Variant: kit.Outline, OnClick: func() { p.open(panel{splitVerb, id}) }}, loose != nil || excess != nil
}

// needsCategory reports that a payment has none and could have one.
func needsCategory(row transactions.Row) bool { return row.NoCategory && row.Parts == 0 }

// partNeedsCategory reports that a part of a split payment has no category.
func partNeedsCategory(row transactions.Row) bool {
	return row.Waiting && row.NoCategory && row.Parts > 0
}

// filingActions file a payment without a category, with one press when there is a suggestion, or lead
// to the parts that do not add up. It is one button, so that the names have the room in a long list:
// another category than the suggested one is in the menu of the row.
func (p *ledger) filingActions(ctx context.Context, row transactions.Row) []widgets.Action {
	if even, needed := p.evening(row.ID, row.Loose, row.Excess); needed {
		return []widgets.Action{even}
	}
	if partNeedsCategory(row) {
		return []widgets.Action{{ID: "choose", Label: kit.Msg("web.transactions.do.choose"), Variant: kit.Outline, OnClick: func() { p.open(panel{splitVerb, row.ID}) }}}
	}
	if !needsCategory(row) {
		return nil
	}
	if row.Suggested == nil {
		return []widgets.Action{{ID: "choose", Label: kit.Msg("web.transactions.do.choose"), Variant: kit.Outline, OnClick: func() { p.open(panel{fileVerb, row.ID}) }}}
	}
	return []widgets.Action{p.using(ctx, *row.Suggested, row.Ref)}
}

// using is the button that files payments in a suggested category. One that a service suggested has a plus
// on its border.
func (p *ledger) using(ctx context.Context, use transactions.Suggestion, refs ...transactions.Ref) widgets.Action {
	out := widgets.Action{
		ID: "use", Label: kit.Msg("web.transactions.do.use", i18n.Str("category", use.Category)), Variant: kit.Outline,
		OnClick: func() { p.file(ctx, use, refs...) },
	}
	if use.Why == transactions.WhySmart {
		return design.Smart(ctx, out)
	}
	return out
}

// menu is what people do with a row without opening it.
func (p *ledger) menu(ctx context.Context, row transactions.Row) []widgets.MenuEntry {
	entry := func(id string, do func()) widgets.MenuEntry {
		return widgets.MenuEntry{ID: id, Label: kit.Msg("web.transactions.do." + id), OnSelect: do}
	}
	var out []widgets.MenuEntry
	if row.CanCategorize {
		word := "category"
		if needsCategory(row) {
			word = "choose"
			if row.Suggested != nil {
				word = "other"
			}
		}
		out = append(out, entry(word, func() { p.open(panel{fileVerb, row.ID}) }))
	}
	out = append(out, entry("edit", func() { p.open(panel{editVerb, row.ID}) }))
	if row.Flow != transactions.Moved && row.CanCategorize {
		out = append(out, entry("split", func() { p.open(panel{splitVerb, row.ID}) }))
	}
	if row.CanAccept {
		out = append(out, entry("right", func() { p.accept(ctx, row.Ref) }))
	}
	return append(out, widgets.MenuEntry{Separator: true}, entry("delete", func() { p.remove(ctx, row.Ref) }))
}
