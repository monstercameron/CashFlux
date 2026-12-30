// SPDX-License-Identifier: MIT

// Package loans is the view of the Debt page that says when a loan is paid off and what paying more
// would save. page.go holds the view and what its address asks for, answer.go the sentences at the
// top, ways.go the picture of all loans and list.go the list, course.go the picture of one loan with
// more.go, the extra amount to try in it, years.go its payments, details.go what the loan is, editor.go
// its form, and copy.go the wording.
package loans

import (
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/h"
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
	detailsKey = "details"
)

// view is the view while it is open.
type view struct {
	area        loans.API
	rc          *router.Context
	data        *design.Data[loans.Page]
	lift        bool
	allRef      *h.ElRef
	listRef     *h.ElRef
	focusTarget *rx.Signal[string]
	prevAccount string
	leaveID     string
}

// View returns the loans, for the Debt page to put below its head. It has its own answer, and draws
// its own drawer for ?edit=<id>.
func View(ctx context.Context, rc *router.Context, area loans.API) h.Node {
	return ViewWith(ctx, rc, area, nil)
}

// ViewWith returns the loans and lifts its opening into onOpening when non-nil instead of drawing
// it inside the body.
func ViewWith(ctx context.Context, rc *router.Context, area loans.API, onOpening func(*design.Opening)) h.Node {
	asked := func(t *rx.Track) loans.View {
		return loans.View{MemberID: rc.Query(t, design.MemberKey), AccountID: rc.Query(t, accountKey), Extra: rc.Query(t, extraKey)}
	}
	v := &view{area: area, rc: rc, data: design.ReadBy(ctx, asked, area.Page), lift: onOpening != nil, allRef: &h.ElRef{}, listRef: &h.ElRef{}, focusTarget: rx.New("")}
	v.prevAccount = rc.PeekQuery(accountKey)
	rx.WatchSync(ctx, func(t *rx.Track) {
		p, ok := v.data.Get(t)
		now := rc.Query(t, accountKey)
		prev := v.prevAccount
		v.prevAccount = now
		if now != "" && prev == "" && now != prev {
			v.focusTarget.Set("all")
		} else if now == "" && v.leaveID != "" && ok && p.Loan == nil {
			v.focusTarget.Set("row:" + v.leaveID)
			v.leaveID = ""
		}
		target := v.focusTarget.Get(t)
		if target == "" || !ok {
			return
		}
		rx.AfterCommit(ctx, func() {
			if v.focusTarget.Peek() != target {
				return
			}
			if target == "all" {
				if p, ok := v.data.Get(rx.Untracked()); !ok || p.Loan == nil {
					return
				}
				v.allRef.Focus()
				v.focusTarget.Set("")
				return
			}
			want := target[len("row:"):]
			for _, el := range v.listRef.FindAll(`[data-control="title"]`) {
				if row := el.Closest("[data-row]"); row != nil && row.Data("row") == want {
					el.Focus()
					v.focusTarget.Set("")
					return
				}
			}
		})
	})
	if onOpening != nil {
		language := design.Tongue(ctx)
		rx.WatchSync(ctx, func(t *rx.Track) {
			_ = language(t)
			p, ok := v.data.Get(t)
			if !ok || p.Gone || len(p.Loans)+len(p.PaidOff) == 0 {
				onOpening(nil)
				return
			}
			onOpening(v.opening(ctx, p))
		})
	}
	return h.Fragment(
		design.Load(ctx, design.LoadOpts[loans.Page]{Data: v.data, Lines: 6, View: v.body}),
		v.editor(ctx),
		v.sheet(ctx),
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
		if v.lift {
			return evidence(ctx, page)
		}
		return stack(ctx,
			func(ctx context.Context) h.Node {
				return design.OpeningPart(ctx, func(t *rx.Track) *design.Opening { return v.opening(ctx, page(t)) })
			},
			func(ctx context.Context) h.Node { return evidence(ctx, page) },
		)
	})
}

// loan is one loan in full: the picture with what to try in it, and its payments. What the loan is
// stands in a sheet, or here when there is nothing else to show.
func (v *view) loan(ctx context.Context, page rx.Getter[loans.Page]) h.Node {
	loan := oneLoan(page)
	type parts struct {
		account string
		course  bool
	}
	return h.Key(func(t *rx.Track) parts {
		l := loan(t)
		return parts{account: l.AccountID, course: hasCourse(l)}
	}, func(ctx context.Context, has parts) h.Node {
		if !has.course {
			return v.details(ctx, page, loan)
		}
		return stack(ctx,
			func(ctx context.Context) h.Node { return v.course(ctx, page, loan) },
			func(context.Context) h.Node {
				return h.If(func(t *rx.Track) bool { return loan(t).TwoWeeks != nil }, func(ctx context.Context) h.Node { return v.twoWeeks(ctx, loan) })
			},
			func(context.Context) h.Node {
				return h.If(func(t *rx.Track) bool { return len(loan(t).Years) > 0 }, func(ctx context.Context) h.Node { return years(ctx, loan) })
			},
		)
	})
}

// oneLoan is the loan that is looked at.
func oneLoan(page rx.Getter[loans.Page]) rx.Getter[loans.Loan] {
	return func(t *rx.Track) loans.Loan {
		if l := page(t).Loan; l != nil {
			return *l
		}
		return loans.Loan{}
	}
}

// hasCourse says that there is something to draw or to try.
func hasCourse(l loans.Loan) bool { return len(l.Stops) > 0 }

func stack(ctx context.Context, items ...func(context.Context) h.Node) h.Node {
	return design.Stacked(ctx, items...)
}

// nothing says that there are no loans, or none of the member the page is limited to.
func (v *view) nothing(ctx context.Context, page rx.Getter[loans.Page]) h.Node {
	type emptyKey struct {
		member string
		shared bool
	}
	return h.Key(func(t *rx.Track) emptyKey {
		p := page(t)
		return emptyKey{member: p.Member, shared: p.SharedOnly}
	}, func(ctx context.Context, k emptyKey) h.Node {
		if k.shared || k.member != "" {
			title := kit.Msg("web.loans.empty.shared")
			if !k.shared {
				title = kit.Msg("web.loans.empty.member", design.Named("member", k.member))
			}
			return design.EmptyState(ctx, widgets.EmptyOpts{
				Title: title, Text: kit.Msg("web.loans.empty.member.text"), HeadingLevel: 2,
				Actions: []widgets.Action{{ID: "everyone", Label: kit.Msg("web.loans.empty.everyone"), Variant: kit.Secondary, OnClick: func() { v.rc.SetQuery(design.MemberKey, "") }}},
			})
		}
		o := widgets.EmptyOpts{Title: kit.Msg("web.loans.empty.title"), Text: kit.Msg("web.loans.empty.text"), HeadingLevel: 2}
		if page(rx.Untracked()).CanEdit {
			o.Actions = []widgets.Action{{ID: "add", Label: kit.Msg("web.loans.empty.add"), Variant: kit.Outline, Href: "/accounts?open=" + design.OpenNew}}
		}
		return design.EmptyState(ctx, o)
	})
}

func seeLoan(id string) string { return "?" + accountKey + "=" + url.QueryEscape(id) }

func editLoan(id string) string { return "?" + editKey + "=" + url.QueryEscape(id) }

func confirmBalance(id string) string { return "/accounts?confirm=" + url.QueryEscape(id) }

// leave goes back to the list. An extra amount belongs to the loan it was tried on.
func (v *view) leave() {
	v.leaveID = v.rc.PeekQuery(accountKey)
	v.rc.SetQuery(extraKey, "", router.WithReplace())
	v.rc.SetQuery(accountKey, "")
}

// try changes the extra amount. The new address takes the place of the one before, so that Back
// leaves the loan instead of walking through every amount.
func (v *view) try(amount string) {
	if amount != v.rc.PeekQuery(extraKey) {
		design.SetWord(v.rc, extraKey, amount)
	}
}

// addressAmount writes an amount as the address holds it: "51.67". Nothing extra is no word at all.
func addressAmount(m money.Money) string {
	if m.IsZero() {
		return ""
	}
	return money.FormatMinor(m.Amount, currency.Decimals(m.Currency))
}
