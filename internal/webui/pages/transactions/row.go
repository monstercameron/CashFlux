// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

type dayCache struct {
	parts  map[time.Time]string
	labels map[time.Time]string
}

func (c *dayCache) part(day time.Time) string {
	if c == nil {
		return design.PartOfDay(day)
	}
	if s, ok := c.parts[day]; ok {
		return s
	}
	if c.parts == nil {
		c.parts = make(map[time.Time]string, 16)
	}
	s := design.PartOfDay(day)
	c.parts[day] = s
	return s
}

func (c *dayCache) label(ctx context.Context, day, today time.Time) string {
	if c == nil {
		return design.DayStarts(ctx, day, today)
	}
	if s, ok := c.labels[day]; ok {
		return s
	}
	if c.labels == nil {
		c.labels = make(map[time.Time]string, 16)
	}
	s := design.DayStarts(ctx, day, today)
	c.labels[day] = s
	return s
}

func (p *ledger) rows(ctx context.Context, s sheet, rows []transactions.Row) []design.Row {
	return p.rowsWith(ctx, s, rows, p.rowLinkers(s.look.table()), &dayCache{})
}

func (p *ledger) rowsWith(ctx context.Context, s sheet, rows []transactions.Row, links rowLinkers, days *dayCache) []design.Row {
	out := make([]design.Row, len(rows))
	for i, row := range rows {
		out[i] = p.row(ctx, s, row, links, days)
	}
	return out
}

func (p *ledger) row(ctx context.Context, s sheet, row transactions.Row, links rowLinkers, days *dayCache) design.Row {
	out := design.Row{
		ID: row.ID, Part: days.part(row.Day), Title: titleOf(ctx, row), Href: links.open.of(row.ID),
		Facts: p.facts(ctx, s, row, links, days), Note: note(ctx, s, row), Total: &kernel.Total{Amount: row.Amount},
	}
	out.Signed = row.Flow != transactions.Moved || s.aboutAccount()
	if !row.LeftOut {
		switch row.Flow {
		case transactions.In:
			out.Tone = design.Good
		case transactions.Out:
			out.Tone = design.Bad
		}
	}
	if between(s, row) {
		from, to := row.Account, row.Other
		if row.Arrives {
			from, to = row.Other, row.Account
		}
		if s.look.table() {
			out.Title = i18n.T(ctx, "web.transactions.between.table", design.Named("from", from), design.Named("to", to))
		} else {
			// Money that only changed its place is not spent: it says from where to where, and no sign.
			// A table has a column for each of the two.
			out.Title = i18n.T(ctx, "web.transactions.between", design.Named("from", from), design.Named("to", to))
			out.Total, out.Reading = nil, i18n.T(ctx, "web.transactions.moved", i18n.Str("amount", design.FullAmount(row.Amount.Abs())))
		}
	}
	switch row.Mark {
	case transactions.MarkTwice, transactions.MarkUnpaired, transactions.MarkHigh, transactions.MarkUneven:
		out.NoteTone = design.Watch
	}
	if out.Note == "" && row.NoCategory {
		out.Note, out.NoteTone = i18n.T(ctx, "web.transactions.note.category"), design.Watch
	}
	if s.CanEdit {
		ref, leftOut := row.Ref, row.LeftOut
		out.Actions = p.filingActions(ctx, row)
		if len(out.Actions) > 0 {
			out.ActionLabels = p.filingActionLabels(ctx, out.Actions, out.Title)
		}
		out.Menu = txnRowMenu(row)
		out.OnMenu = func(id string) { p.chooseRowMenu(ctx, ref, leftOut, id) }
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
		return i18n.T(ctx, key, design.Named("account", row.Other))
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
func (p *ledger) facts(ctx context.Context, s sheet, row transactions.Row, links rowLinkers, days *dayCache) []design.Fact {
	if s.look.table() {
		return p.tableFacts(ctx, s, row, links)
	}
	out := make([]design.Fact, 0, 5)
	by, transfer := s.look.by, row.Flow == transactions.Moved && row.Other != ""
	if by != transactions.ByDay || s.look.flat() {
		out = append(out, design.Fact{Text: days.label(ctx, row.Day, s.Today)})
	}
	if by != transactions.ByCategory {
		fact := design.Fact{Sign: iconOf(row)}
		if !transfer {
			fact.Text = categoryOf(ctx, row)
		}
		out = append(out, fact)
	}
	if by != transactions.ByAccount && !s.aboutAccount() {
		fact := design.Fact{}
		if !transfer {
			fact.Text = row.Account
		}
		out = append(out, fact)
	}
	if s.forSome {
		fact := design.Fact{}
		if row.ForOthers && !transfer {
			fact.Text = i18n.T(ctx, "web.transactions.for", design.Named("name", ownersText(ctx, row.Members, row.ForHousehold, true)))
		}
		out = append(out, fact)
	}
	if s.Balances {
		fact := design.Fact{}
		if row.Balance != nil {
			switch {
			case s.DebtBalances && row.Balance.IsPositive():
				fact.Text = i18n.T(ctx, "web.transactions.after.favor", i18n.Str("balance", design.AmountText(*row.Balance)))
			case s.DebtBalances:
				fact.Text = i18n.T(ctx, "web.transactions.after.owed", i18n.Str("balance", design.AmountText(row.Balance.Abs())))
			default:
				fact.Text = i18n.T(ctx, "web.transactions.after", i18n.Str("balance", design.AmountText(*row.Balance)))
			}
		}
		out = append(out, fact)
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
		return design.Plural(ctx, "web.transactions.parts", row.Parts)
	case row.Flow == transactions.Moved && row.Other != "":
		return i18n.T(ctx, "web.transactions.transfer")
	case row.Flow == transactions.Correction:
		return i18n.T(ctx, "web.transactions.correction")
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
			return i18n.T(ctx, key+".day", i18n.Str("day", design.DayStarts(ctx, row.Day, s.Today)))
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
			if row.MoneyBack {
				return i18n.T(ctx, "web.transactions.note.moneyBack")
			}
			return ""
		}
		if row.Flow == transactions.In {
			key += ".in"
		}
		return i18n.T(ctx, key, i18n.Str("amount", design.AmountText(*row.Back)))
	case transactions.MarkHigh:
		return i18n.T(ctx, key, design.Count("count", row.Times))
	case transactions.MarkFound:
		return i18n.T(ctx, key, design.Named("text", row.Matched))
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

func (p *ledger) filingActionLabels(ctx context.Context, actions []widgets.Action, payee string) []kit.Text {
	labels := make([]kit.Text, len(actions))
	for i, act := range actions {
		action := act
		labels[i] = kit.Fn(func(t *rx.Track) string {
			return i18n.T(ctx, "web.transactions.do.for",
				i18n.Str("action", action.Label.Getter(ctx)(t)),
				design.Named("payee", payee))
		})
	}
	return labels
}

// using is the button that files payments in a suggested category. One that a service suggested has a plus
// on its border.
func (p *ledger) using(ctx context.Context, use transactions.Suggestion, refs ...transactions.Ref) widgets.Action {
	out := widgets.Action{
		ID: "use", Label: kit.Msg("web.transactions.do.use", design.Named("category", use.Category)), Variant: kit.Outline,
		OnClick: func() { p.file(ctx, use, refs...) },
	}
	if use.Why == transactions.WhySmart {
		return design.Smart(ctx, out)
	}
	return out
}

type txnMenuKey struct {
	catWord        string
	canSplit       bool
	canTransfer    bool
	canLeave       bool
	leftOut        bool
	canAccept      bool
	pairedTransfer bool
}

var txnMenuTable = buildTxnMenuTable()

func buildTxnMenuTable() map[txnMenuKey][]widgets.MenuEntry {
	out := make(map[txnMenuKey][]widgets.MenuEntry, 256)
	entry := func(id string) widgets.MenuEntry {
		return widgets.MenuEntry{ID: id, Label: kit.Msg("web.transactions.do." + id)}
	}
	for _, word := range []string{"", "category", "choose", "other"} {
		for _, canSplit := range []bool{false, true} {
			for _, canTransfer := range []bool{false, true} {
				for _, canLeave := range []bool{false, true} {
					for _, leftOut := range []bool{false, true} {
						if !canLeave && leftOut {
							continue
						}
						for _, canAccept := range []bool{false, true} {
							for _, pairedTransfer := range []bool{false, true} {
								if pairedTransfer && (canSplit || canTransfer || canLeave) {
									continue
								}
								var entries []widgets.MenuEntry
								if word != "" {
									entries = append(entries, entry(word))
								}
								entries = append(entries, entry("edit"))
								if canSplit {
									entries = append(entries, entry("split"))
								}
								if canTransfer {
									entries = append(entries, entry("transfer"))
								}
								if canLeave {
									entries = append(entries, widgets.MenuEntry{
										ID:      "leave",
										Label:   kit.Msg("web.transactions.do.leave"),
										Checked: rx.Const(leftOut),
									})
								}
								if canAccept {
									entries = append(entries, entry("right"))
								}
								del := entry("delete")
								if pairedTransfer {
									del = widgets.MenuEntry{ID: "deleteTransfer", Label: kit.Msg("web.transactions.do.deleteTransfer")}
								}
								entries = append(entries, widgets.MenuEntry{Separator: true}, del)
								out[txnMenuKey{word, canSplit, canTransfer, canLeave, leftOut, canAccept, pairedTransfer}] = entries
							}
						}
					}
				}
			}
		}
	}
	return out
}

func txnRowMenu(row transactions.Row) []widgets.MenuEntry {
	word := ""
	if row.CanCategorize {
		word = "category"
		if needsCategory(row) {
			word = "choose"
			if row.Suggested != nil {
				word = "other"
			}
		}
	}
	normal := row.Flow != transactions.Moved && row.Flow != transactions.Correction
	canSplit := normal && row.CanCategorize
	canTransfer := normal && row.CanCategorize
	canLeave := normal
	pairedTransfer := row.Flow == transactions.Moved && row.Mark != transactions.MarkUnpaired
	return txnMenuTable[txnMenuKey{word, canSplit, canTransfer, canLeave, canLeave && row.LeftOut, row.CanAccept, pairedTransfer}]
}

func (p *ledger) chooseRowMenu(ctx context.Context, ref transactions.Ref, leftOut bool, id string) {
	switch id {
	case "category", "choose", "other":
		p.open(panel{fileVerb, ref.ID})
	case "edit":
		p.open(panel{editVerb, ref.ID})
	case "split":
		p.open(panel{splitVerb, ref.ID})
	case "transfer":
		p.open(panel{transferVerb, ref.ID})
	case "leave":
		p.leaveOut(ctx, ref, !leftOut)
	case "right":
		p.accept(ctx, ref)
	case "delete":
		p.remove(ctx, ref)
	case "deleteTransfer":
		p.removeTransfer(ctx, ref)
	}
}
