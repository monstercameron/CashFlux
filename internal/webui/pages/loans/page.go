// SPDX-License-Identifier: MIT

// Package loans is the view of the Debt page that says when a loan is paid off and what paying more
// would save. page.go holds the view and what its address asks for, answer.go the sentences at the
// top, list.go the loans, more.go the extra amount to try, course.go the chart and the years,
// details.go what the loan is, editor.go its form, and copy.go the wording.
package loans

import (
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The words of the address besides the shared ones.
const (
	accountKey = "account"
	extraKey   = "extra"
	editKey    = "edit"
)

// view is the view while it is open.
type view struct {
	area loans.API
	rc   *router.Context
	data *design.Data[loans.Page]
}

// View returns the loans, for the Debt page to put below its head. It has its own answer, and draws
// its own drawer for ?edit=<id>.
func View(ctx context.Context, rc *router.Context, area loans.API) h.Node {
	asked := func(t *rx.Track) loans.View {
		return loans.View{MemberID: rc.Query(t, design.MemberKey), AccountID: rc.Query(t, accountKey), Extra: rc.Query(t, extraKey)}
	}
	v := &view{area: area, rc: rc, data: design.ReadBy(ctx, asked, area.Page)}
	return h.Fragment(
		design.Load(ctx, design.LoadOpts[loans.Page]{Data: v.data, Lines: 6, View: v.body}),
		v.editor(ctx),
	)
}

// shape says which parts there are to draw. Within one, texts and figures change in place.
type shape struct{ gone, empty, one bool }

func (v *view) body(ctx context.Context, page rx.Getter[loans.Page]) h.Node {
	return h.Key(func(t *rx.Track) shape {
		p := page(t)
		return shape{gone: p.Gone, empty: len(p.Loans)+len(p.PaidOff) == 0, one: p.Loan != nil}
	}, func(ctx context.Context, s shape) h.Node {
		evidence := v.list
		switch {
		case s.gone:
			return design.Gone(ctx, v.leave)
		case s.one:
			evidence = v.loan
		case s.empty:
			return v.nothing(ctx, page)
		}
		return stack(ctx,
			func(ctx context.Context) h.Node {
				return design.OpeningPart(ctx, func(t *rx.Track) *design.Opening { return v.opening(ctx, page(t)) })
			},
			func(ctx context.Context) h.Node { return evidence(ctx, page) },
		)
	})
}

// loan is one loan in full: what to play with and what it does at the left, the years and the details
// at the right, and all of it in one column where there is no room.
func (v *view) loan(ctx context.Context, page rx.Getter[loans.Page]) h.Node {
	loan := func(t *rx.Track) loans.Loan {
		if l := page(t).Loan; l != nil {
			return *l
		}
		return loans.Loan{}
	}
	// Without stops the loan has no figures to try, and without years no payments to list.
	parts := func(t *rx.Track) struct{ stops, years bool } {
		l := loan(t)
		return struct{ stops, years bool }{len(l.Stops) > 0, len(l.Years) > 0}
	}
	return h.Key(parts, func(ctx context.Context, has struct{ stops, years bool }) h.Node {
		details := func(ctx context.Context) h.Node { return v.details(ctx, page, loan) }
		var left, right []func(context.Context) h.Node
		if has.stops {
			left = append(left, func(ctx context.Context) h.Node { return v.more(ctx, page, loan) })
		}
		if has.years {
			left = append(left, func(ctx context.Context) h.Node { return chart(ctx, loan) })
			right = append(right, func(ctx context.Context) h.Node { return years(ctx, loan) })
		}
		if right = append(right, details); len(left) == 0 {
			return stack(ctx, right...)
		}
		return widgets.Stack(ctx, widgets.StackOpts{
			Grid: true, Responsive: widgets.ResponsiveColumns{Base: 1, MD: 1, LG: 2},
			Items: []func(context.Context) h.Node{
				func(ctx context.Context) h.Node { return stack(ctx, left...) },
				func(ctx context.Context) h.Node { return stack(ctx, right...) },
			},
		})
	})
}

func stack(ctx context.Context, items ...func(context.Context) h.Node) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Items: items, Gap: widgets.GapLG})
}

// nothing says that there are no loans, or none of the member the page is limited to.
func (v *view) nothing(ctx context.Context, page rx.Getter[loans.Page]) h.Node {
	return h.Key(func(t *rx.Track) string { return page(t).Member }, func(ctx context.Context, member string) h.Node {
		if member != "" {
			return widgets.EmptyState(ctx, widgets.EmptyOpts{
				Title: kit.Msg("web.loans.empty.member", i18n.Str("member", member)), Text: kit.Msg("web.loans.empty.member.text"), HeadingLevel: 2,
				Actions: []widgets.Action{{ID: "everyone", Label: kit.Msg("web.loans.empty.everyone"), Variant: kit.Secondary, OnClick: func() { v.rc.SetQuery(design.MemberKey, "") }}},
			})
		}
		o := widgets.EmptyOpts{Title: kit.Msg("web.loans.empty.title"), Text: kit.Msg("web.loans.empty.text"), HeadingLevel: 2}
		if page(rx.Untracked()).CanEdit {
			o.Actions = []widgets.Action{{ID: "add", Label: kit.Msg("web.loans.empty.add"), Variant: kit.Outline, Href: "/accounts?open=" + design.OpenNew}}
		}
		return widgets.EmptyState(ctx, o)
	})
}

func seeLoan(id string) string { return "?" + accountKey + "=" + url.QueryEscape(id) }

func editLoan(id string) string { return "?" + editKey + "=" + url.QueryEscape(id) }

func confirmBalance(id string) string { return "/accounts?confirm=" + url.QueryEscape(id) }

// leave goes back to the list. An extra amount belongs to the loan it was tried on.
func (v *view) leave() {
	v.rc.SetQuery(extraKey, "", router.WithReplace())
	v.rc.SetQuery(accountKey, "")
}

// try changes the extra amount. The new address takes the place of the one before, so that Back
// leaves the loan instead of walking through every amount.
func (v *view) try(amount string) {
	if amount != v.rc.PeekQuery(extraKey) {
		v.rc.SetQuery(extraKey, amount, router.WithReplace(), router.WithScroll(false))
	}
}

// addressAmount writes an amount as the address holds it: "51.67". Nothing extra is no word at all.
func addressAmount(m money.Money) string {
	if m.IsZero() {
		return ""
	}
	return money.FormatMinor(m.Amount, currency.Decimals(m.Currency))
}
