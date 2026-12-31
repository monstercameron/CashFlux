// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"net/url"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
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
		return design.SayCount("web.transactions.review."+key, n, design.Figure("count", design.CountText(n), design.Plain))
	}
	title := "title"
	if s.look.view().Time.Kind == transactions.AllDays {
		title = "all.title"
	}
	out := &design.Opening{Answer: []design.Sentence{count(title, review.Count)}}
	if review.Ready > 0 {
		if review.Count == 1 && review.Ready == 1 {
			out.Answer = append(out.Answer, design.Say("web.transactions.review.ready.one"))
		} else {
			out.Answer = append(out.Answer, count("ready", review.Ready))
		}
	}
	switch {
	case !review.CanEdit:
	case review.NoCategories:
		out.Links = append(out.Links, startSet())
	case review.FirstID != "":
		out.Links = append(out.Links, widgets.Action{ID: "start", Label: kit.Msg("web.transactions.review.start"), OnClick: func() { p.open(panel{fileVerb, review.FirstID}) }})
	}
	out.Links = append(out.Links, widgets.Action{ID: "leave", Label: p.leaveLabel(s.Today), OnClick: p.leaveReview})
	return out
}

func (p *ledger) leaveLabel(today time.Time) kit.Text {
	if p.returnTo == "" {
		return kit.Msg("web.transactions.done.do")
	}
	q, _ := url.ParseQuery(p.returnTo)
	if m, err := time.Parse(monthLayout, q.Get(monthKey)); err == nil {
		return kit.Msg("web.transactions.done.back", i18n.Str("where", monthName(m, today)))
	}
	if y := q.Get(yearKey); y != "" {
		if _, err := time.Parse("2006", y); err == nil {
			return kit.Msg("web.transactions.done.back", i18n.Str("where", y))
		}
	}
	return kit.Msg("web.transactions.done.backList")
}

func (p *ledger) watchLeaveReview(ctx context.Context) {
	prev := p.look(rx.Untracked()).layout
	rx.WatchSync(ctx, func(t *rx.Track) {
		cur := p.look(t).layout
		if prev == reviewing && cur != reviewing {
			p.returnTo = ""
		}
		prev = cur
	})
}

func (p *ledger) leaveReview() {
	if target := p.returnTo; target != "" {
		p.returnTo = ""
		at := p.rc.Location(rx.Untracked())
		p.rc.Navigate(at.Path+"?"+target, router.WithReplace(), router.WithScroll(false))
		return
	}
	p.show(without(reviewKey, monthsKey))
}

// waiting is the review: one sortable table in a wide window, and tier groups below ds.AtLG.
func (p *ledger) waiting(ctx context.Context, now shape, s rx.Getter[sheet]) h.Node {
	done := func(ctx context.Context) h.Node {
		return design.EmptyState(ctx, widgets.EmptyOpts{
			Title: kit.Msg("web.transactions.done.title"), Compact: true, HeadingLevel: 2,
			Actions: []widgets.Action{{ID: "all", Label: p.leaveLabel(p.today(rx.Untracked())), Variant: kit.Secondary, OnClick: p.leaveReview}},
		})
	}
	return h.IfElse(func(t *rx.Track) bool { return s(t).review.Count == 0 }, done, func(ctx context.Context) h.Node {
		if now.table {
			return p.reviewTable(ctx, now, s)
		}
		o := design.RowsOpts{
			Label: kit.Msg("web.transactions.review.label"), Selection: p.reviewChosen, Keys: p.reviewKeys(ctx),
			Groups: func(t *rx.Track) []design.Group {
				s := s(t)
				openLink := p.rowLinkers(false).open
				out := make([]design.Group, len(s.review.Tiers))
				for i, tier := range s.review.Tiers {
					out[i] = design.Group{ID: string(tier.Kind), Title: i18n.T(ctx, "web.transactions.review."+string(tier.Kind)), Count: tier.Count}
					if tier.Kind == transactions.TierSure && s.CanEdit {
						out[i].Action = p.useAll(ctx, s.review, "all", "web.transactions.review.all")
					}
					for _, merchant := range tier.Merchants {
						out[i].Rows = append(out[i].Rows, p.merchant(ctx, s, tier.Kind, merchant, false, openLink))
					}
				}
				return out
			},
		}
		return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node { return design.Rows(ctx, o) },
			func(ctx context.Context) h.Node { return p.reviewSelectionBar(ctx) },
		}})
	})
}

// useAll files everything the app is sure of. One undo takes all of it back.
func (p *ledger) useAll(ctx context.Context, review transactions.Review, id, labelKey string) *widgets.Action {
	if review.SureCount < 2 || len(review.Sure) == 0 {
		return nil
	}
	choices, count := review.Sure, review.SureCount
	var allRefs []transactions.Ref
	for _, c := range choices {
		allRefs = append(allRefs, c.Transactions...)
	}
	return &widgets.Action{ID: id, Label: kit.Lit(design.Plural(ctx, labelKey, count)), Variant: kit.Outline, OnClick: func() {
		p.queueRefs("useAll", design.Plural(ctx, "web.transactions.did.filedAll", count), allRefs, func(ctx context.Context) (kernel.Receipt, error) { return p.area.CategorizeAll(ctx, choices) })
	}}
}

func (p *ledger) merchant(ctx context.Context, s sheet, tier transactions.TierKind, m transactions.Merchant, table bool, openLink verbLinker) design.Row {
	first := m.Transactions[0].ID
	out := design.Row{ID: m.ID, Title: m.Payee, Href: openLink.of(first), Total: &m.Total, Signed: true, Note: why(ctx, m)}
	if !m.Unpaired {
		switch {
		case m.Total.Amount.IsPositive():
			out.Tone = design.Good
		case m.Total.Amount.IsNegative():
			out.Tone = design.Bad
		}
	}
	if m.Payee == "" {
		out.Title = i18n.T(ctx, "web.transactions.unnamed")
	}
	days := design.DayStarts(ctx, m.To, s.Today)
	if !m.From.Equal(m.To) {
		from, to := ends(ctx, design.DayAlone, m.From, m.To, s.Today)
		days = capital(i18n.T(ctx, "web.transactions.days", i18n.Str("from", from), i18n.Str("to", to)))
	}
	if table {
		switch {
		case m.Suggested != nil: // the button or the viewer's Category column names the category
			out.Note = because(ctx, "web.transactions.review.short.", *m.Suggested)
		case !s.CanEdit && m.Category != "": // the viewer's Category column already names the category
			switch {
			case m.Times >= 2:
				out.Note = i18n.T(ctx, "web.transactions.note.high", design.Count("count", m.Times))
			case m.ByItself:
				out.Note = i18n.T(ctx, "web.transactions.review.short.itself")
			default:
				out.Note = i18n.T(ctx, "web.transactions.review.short.flagged")
			}
		}
		out.Facts = reviewFacts(ctx, m, days, s.CanEdit)
	} else {
		out.Facts = []design.Fact{{Text: days}}
		if n := len(m.Transactions); n > 1 {
			out.Facts = append(out.Facts, design.Fact{Text: design.Plural(ctx, "web.transactions.review.count", n)})
		}
	}
	if s.CanEdit {
		out.Actions, out.Menu = p.settle(ctx, tier, m, first)
		if len(out.Actions) > 0 {
			out.ActionLabels = p.filingActionLabels(ctx, out.Actions, out.Title)
		}
	}
	return out
}

// why says what the app thinks, or what is wrong.
func why(ctx context.Context, m transactions.Merchant) string {
	switch {
	case m.Suggested != nil:
		return because(ctx, "web.transactions.review.", *m.Suggested)
	case m.Category != "":
		cat := design.Named("category", m.Category)
		switch {
		case m.Times >= 2:
			return i18n.T(ctx, "web.transactions.review.filed.high", cat, design.Count("count", m.Times))
		case m.ByItself:
			return i18n.T(ctx, "web.transactions.review.filed.itself", cat)
		default:
			return i18n.T(ctx, "web.transactions.review.filed.flagged", cat)
		}
	case m.Account != "":
		return i18n.T(ctx, "web.transactions.review.to", design.Named("account", m.Account))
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

// settle returns the one button and the optional menu entries for a waiting shop.
func (p *ledger) settle(ctx context.Context, tier transactions.TierKind, m transactions.Merchant, first string) ([]widgets.Action, []widgets.MenuEntry) {
	action := func(id, label string, variant kit.Variant, do func(), args ...i18n.Arg) widgets.Action {
		return widgets.Action{ID: id, Label: kit.Msg("web.transactions."+label, args...), Variant: variant, OnClick: do}
	}
	entry := func(id, label string, do func()) widgets.MenuEntry {
		return widgets.MenuEntry{ID: id, Label: kit.Msg("web.transactions." + label), OnSelect: do}
	}
	choose := func() { p.open(panel{fileVerb, first}) }
	pair := func() { p.open(panel{transferVerb, first}) }
	single := len(m.Transactions) == 1
	extras := func(includeTransfer bool) []widgets.MenuEntry {
		if !single {
			return nil
		}
		var out []widgets.MenuEntry
		if includeTransfer {
			out = append(out, entry("transfer", "do.transfer", pair))
		}
		out = append(out, entry("edit", "do.edit", func() { p.open(panel{editVerb, first}) }))
		return out
	}
	switch {
	case m.Suggested != nil:
		return []widgets.Action{p.using(ctx, *m.Suggested, m.Transactions...)},
			append([]widgets.MenuEntry{entry("other", "do.other", choose)}, extras(true)...)
	case tier == transactions.TierTransfer:
		return []widgets.Action{action("transfer", "do.transfer", kit.Outline, pair)},
			append([]widgets.MenuEntry{entry("payment", "review.pay", func() { p.accept(ctx, m.Transactions...) })}, extras(false)...)
	case m.CanAccept && m.Category != "":
		return []widgets.Action{action("right", "do.right", kit.Outline, func() { p.accept(ctx, m.Transactions...) })},
			append([]widgets.MenuEntry{entry("category", "do.category", choose)}, extras(true)...)
	case m.Unpaired:
		return []widgets.Action{action("find", "is.unpaired.do", kit.Outline, pair)}, extras(false)
	case m.Unbalanced:
		if even, needed := p.evening(first, m.Loose, m.Excess); needed {
			return []widgets.Action{even}, extras(false)
		}
		return nil, extras(false)
	case m.Unfiled:
		return []widgets.Action{action("choose", "do.choose", kit.Outline, func() { p.open(panel{splitVerb, first}) })}, extras(false)
	}
	return []widgets.Action{action("choose", "do.choose", kit.Outline, choose)}, extras(true)
}
