// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// reviewOpening says how much there is to look at and how much of it the app has an idea for.
func (p *ledger) reviewOpening(s sheet) *design.Opening {
	review := s.review
	if review.Count == 0 {
		return nil
	}
	count := func(key string, n int) design.Sentence {
		return design.SayCount("web.transactions.review."+key, n, design.Figure("count", strconv.Itoa(n), design.Plain))
	}
	title := "title"
	if s.look.view().Time.Kind == transactions.AllDays {
		title = "all.title"
	}
	out := &design.Opening{Answer: []design.Sentence{count(title, review.Count)}}
	if review.Ready > 0 {
		out.Answer = append(out.Answer, count("ready", review.Ready))
	}
	switch {
	case !review.CanEdit:
	case review.NoCategories:
		out.Links = append(out.Links, startSet())
	case review.FirstID != "":
		out.Links = append(out.Links, widgets.Action{ID: "start", Label: kit.Msg("web.transactions.review.start"), OnClick: func() { p.open(panel{fileVerb, review.FirstID}) }})
	}
	out.Links = append(out.Links, widgets.Action{ID: "leave", Label: kit.Msg("web.transactions.done.do"), OnClick: p.leaveReview})
	return out
}

func (p *ledger) leaveReview() { p.show(without(reviewKey, monthsKey)) }

// waiting is the review: a row for each payee, in groups by how much the app can help.
func (p *ledger) waiting(ctx context.Context, s rx.Getter[sheet]) h.Node {
	done := func(ctx context.Context) h.Node {
		return widgets.EmptyState(ctx, widgets.EmptyOpts{
			Title: kit.Msg("web.transactions.done.title"), Compact: true, HeadingLevel: 2,
			Actions: []widgets.Action{{ID: "all", Label: kit.Msg("web.transactions.done.do"), Variant: kit.Secondary, OnClick: p.leaveReview}},
		})
	}
	return h.IfElse(func(t *rx.Track) bool { return s(t).review.Count == 0 }, done, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.transactions.review.label"), Abreast: true, Groups: func(t *rx.Track) []design.Group {
			s := s(t)
			out := make([]design.Group, len(s.review.Tiers))
			for i, tier := range s.review.Tiers {
				out[i] = design.Group{ID: string(tier.Kind), Title: i18n.T(ctx, "web.transactions.review."+string(tier.Kind)), Count: tier.Count}
				if tier.Kind == transactions.TierSure && s.CanEdit {
					out[i].Action = p.useAll(ctx, tier)
				}
				for _, merchant := range tier.Merchants {
					out[i].Rows = append(out[i].Rows, p.merchant(ctx, s, tier.Kind, merchant))
				}
			}
			return out
		}})
	})
}

// useAll files everything the app is sure of. One undo takes all of it back.
func (p *ledger) useAll(ctx context.Context, tier transactions.Tier) *widgets.Action {
	var choices []transactions.Categorized
	count := 0
	for _, m := range tier.Merchants {
		if m.Suggested != nil {
			choices = append(choices, transactions.Categorized{Transactions: m.Transactions, CategoryID: m.Suggested.CategoryID})
			count += len(m.Transactions)
		}
	}
	if len(choices) < 2 {
		return nil
	}
	return &widgets.Action{ID: "all", Label: kit.Lit(plural(ctx, "web.transactions.review.all", count)), Variant: kit.Outline, OnClick: func() {
		p.queue(plural(ctx, "web.transactions.did.filedAll", count), func(ctx context.Context) (kernel.Receipt, error) { return p.area.CategorizeAll(ctx, choices) })
	}}
}

func (p *ledger) merchant(ctx context.Context, s sheet, tier transactions.TierKind, m transactions.Merchant) design.Row {
	first := m.Transactions[0].ID
	out := design.Row{ID: m.ID, Title: m.Payee, Href: p.addressWith(panel{openVerb, first}), Total: &m.Total, Signed: true, Note: why(ctx, m)}
	if m.Payee == "" {
		out.Title = i18n.T(ctx, "web.transactions.unnamed")
	}
	var several design.Fact // a single one leaves its column empty
	if n := len(m.Transactions); n > 1 {
		several.Text = plural(ctx, "web.transactions.review.count", n)
	}
	days := capital(design.Day(ctx, m.To, s.Today))
	if !m.From.Equal(m.To) {
		from, to := ends(ctx, m.From, m.To, s.Today)
		days = capital(i18n.T(ctx, "web.transactions.days", i18n.Str("from", from), i18n.Str("to", to)))
	}
	out.Facts = []design.Fact{{Text: days}, several}
	if s.CanEdit {
		out.Actions = p.settle(ctx, tier, m, first)
	}
	return out
}

// why says what the app thinks, or what is wrong.
func why(ctx context.Context, m transactions.Merchant) string {
	switch {
	case m.Suggested != nil:
		return because(ctx, "web.transactions.review.", *m.Suggested)
	case m.Account != "":
		return i18n.T(ctx, "web.transactions.review.to", i18n.Str("account", m.Account))
	case m.Unpaired:
		return i18n.T(ctx, "web.transactions.note.unpaired")
	case m.Unbalanced:
		if by := unevenBy(ctx, m.Loose, m.Excess); by != "" {
			return by
		}
		return i18n.T(ctx, "web.transactions.review.sum")
	case m.Unfiled:
		return i18n.T(ctx, "web.transactions.note.part.bare")
	}
	return ""
}

// settle are the one or two ways to be done with a payee.
func (p *ledger) settle(ctx context.Context, tier transactions.TierKind, m transactions.Merchant, first string) []widgets.Action {
	action := func(id, label string, variant kit.Variant, do func(), args ...i18n.Arg) widgets.Action {
		return widgets.Action{ID: id, Label: kit.Msg("web.transactions."+label, args...), Variant: variant, OnClick: do}
	}
	choose := func() { p.open(panel{fileVerb, first}) }
	pair := func() { p.open(panel{transferVerb, first}) }
	switch {
	case m.Suggested != nil:
		return []widgets.Action{
			action("use", "do.use", kit.Outline, func() { p.file(ctx, *m.Suggested, m.Transactions...) }, i18n.Str("category", m.Suggested.Category)),
			action("other", "do.other", kit.Ghost, choose),
		}
	case tier == transactions.TierTransfer:
		return []widgets.Action{
			action("transfer", "do.transfer", kit.Outline, pair),
			action("payment", "review.pay", kit.Ghost, func() { p.accept(ctx, m.Transactions...) }),
		}
	case m.Unpaired:
		return []widgets.Action{action("find", "is.unpaired.do", kit.Outline, pair)}
	case m.Unbalanced:
		if even, needed := p.evening(first, m.Loose, m.Excess); needed {
			return []widgets.Action{even}
		}
		return nil
	case m.Unfiled:
		return []widgets.Action{action("choose", "do.choose", kit.Outline, func() { p.open(panel{splitVerb, first}) })}
	}
	return []widgets.Action{action("choose", "do.choose", kit.Outline, choose)}
}
