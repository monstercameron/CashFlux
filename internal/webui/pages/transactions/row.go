// SPDX-License-Identifier: MIT

package transactions

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func (p *ledger) rows(ctx context.Context, s sheet, rows []transactions.Row) []design.Row {
	out := make([]design.Row, len(rows))
	for i, row := range rows {
		out[i] = p.row(ctx, s, row)
	}
	return out
}

func (p *ledger) row(ctx context.Context, s sheet, row transactions.Row) design.Row {
	out := design.Row{
		ID: row.ID, Part: design.PartOfDay(row.Day), Title: titleOf(ctx, row, s.aboutAccount()), Href: p.addressWith(panel{openVerb, row.ID}),
		Facts: facts(ctx, s, row), Note: note(ctx, row), Total: &kernel.Total{Amount: row.Amount},
	}
	out.Signed = row.Flow != transactions.Moved || s.aboutAccount()
	if row.Flow == transactions.In {
		out.Tone = design.Good
	}
	if between(s, row) {
		// Money that only changed its place is not spent: it says from where to where, and no sign.
		out.Title = i18n.T(ctx, "web.transactions.between", i18n.Str("from", row.Account), i18n.Str("to", row.Other))
		out.Total, out.Reading = nil, i18n.T(ctx, "web.transactions.moved", i18n.Str("amount", design.FullAmount(row.Amount.Abs())))
	}
	switch row.Mark {
	case transactions.MarkTwice, transactions.MarkUnpaired, transactions.MarkHigh:
		out.NoteTone = design.Watch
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

// titleOf says who was paid, or where money moved. sided says that the amount is that of the account
// the reader is looking at, so that its sign says which way the money went.
func titleOf(ctx context.Context, row transactions.Row, sided bool) string {
	switch {
	case row.Flow == transactions.Moved && row.Other != "":
		key := "web.transactions.to"
		if sided && row.Amount.IsPositive() {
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
// all of them is left out.
func facts(ctx context.Context, s sheet, row transactions.Row) []design.Fact {
	var out []design.Fact
	add := func(text string) {
		if text != "" {
			out = append(out, design.Fact{Text: text})
		}
	}
	by := s.look.view().By
	if by != transactions.ByDay || row.Mark == transactions.MarkLater {
		add(capital(design.Day(ctx, row.Day, s.Today)))
	}
	if by != transactions.ByCategory {
		add(categoryOf(ctx, row))
	}
	if by != transactions.ByAccount && !s.aboutAccount() && !between(s, row) {
		add(row.Account)
	}
	if s.Members && row.ForOthers {
		add(i18n.T(ctx, "web.transactions.for", i18n.Str("name", listOf(row.Members))))
	}
	if s.Balances && row.Balance != nil {
		add(i18n.T(ctx, "web.transactions.after", i18n.Str("balance", design.AmountText(*row.Balance))))
	}
	return out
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
func note(ctx context.Context, row transactions.Row) string {
	key := "web.transactions.note." + string(row.Mark)
	switch row.Mark {
	case transactions.NoMark:
		return ""
	case transactions.MarkPart:
		if row.Of == nil {
			return ""
		}
		return i18n.T(ctx, key, i18n.Str("amount", design.AmountText(row.Of.Abs())))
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

// needsCategory reports that a payment has none and could have one.
func needsCategory(row transactions.Row) bool {
	return row.Waiting && row.Category == "" && row.Parts == 0 && payment(row)
}

// filingActions file a payment without a category: with one press when there is a suggestion.
func (p *ledger) filingActions(ctx context.Context, row transactions.Row) []widgets.Action {
	if !needsCategory(row) {
		return nil
	}
	choose := widgets.Action{ID: "choose", Label: kit.Msg("web.transactions.do.choose"), Variant: kit.Outline, OnClick: func() { p.open(panel{fileVerb, row.ID}) }}
	if row.Suggested == nil {
		return []widgets.Action{choose}
	}
	choose.Label, choose.Variant = kit.Msg("web.transactions.do.other"), kit.Ghost
	return []widgets.Action{{
		ID: "use", Label: kit.Msg("web.transactions.do.use", i18n.Str("category", row.Suggested.Category)), Variant: kit.Outline,
		OnClick: func() { p.file(ctx, *row.Suggested, row.Ref) },
	}, choose}
}

// menu is what people do with a row without opening it.
func (p *ledger) menu(ctx context.Context, row transactions.Row) []widgets.MenuEntry {
	entry := func(id string, do func()) widgets.MenuEntry {
		return widgets.MenuEntry{ID: id, Label: kit.Msg("web.transactions.do." + id), OnSelect: do}
	}
	var out []widgets.MenuEntry
	if payment(row) {
		out = append(out, entry("category", func() { p.open(panel{fileVerb, row.ID}) }))
	}
	out = append(out, entry("edit", func() { p.open(panel{editVerb, row.ID}) }))
	if row.Waiting {
		out = append(out, entry("right", func() { p.accept(ctx, row.Ref) }))
	}
	return append(out, widgets.MenuEntry{Separator: true}, entry("delete", func() { p.remove(ctx, row.Ref) }))
}
