// SPDX-License-Identifier: MIT

// Package debt is the page that says when the debts are gone and what to pay next. page.go holds the
// head and the switch between the plan, the loans and the cards; the last two are handed in, because
// pages do not import each other. view.go is the plan, answer.go its first words, road.go the way
// out of debt with the slider and bands.go its picture, order.go where the extra goes, list.go the
// debts, detail.go one of them, look.go what the address asks for, and copy.go the wording.
package debt

import (
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The views, as the address names them. The plan has no name.
const (
	viewKey   = "view"
	planView  = "plan"
	loansView = "loans"
	cardsView = "credit"
)

// Views are the parts of the page that other pages draw. Each has its own answer and data, and hands
// its opening up through onOpening so Debt shows it in the page head. A nil one is not offered.
type Views struct {
	Loans, Cards func(ctx context.Context, rc *router.Context, onOpening func(*design.Opening)) h.Node
}

// debts is the page while it is open.
type debts struct {
	area  debt.API
	views Views
	rc    *router.Context
	frame *design.Data[debt.Frame]
	// next is the payment behind the main button. The plan sets it while it is shown.
	next *design.Shared[string]
	// Each view owns its own opening signal so an unmounting tab never clears the next view's answer.
	planOpening  *design.Shared[*design.Opening]
	loansOpening *design.Shared[*design.Opening]
	cardsOpening *design.Shared[*design.Opening]
}

// Page returns the page on the debt area, with the plan alone.
func Page(area debt.API) router.PageFunc { return With(area, Views{}) }

// With returns the page with the views of other pages.
func With(area debt.API, views Views) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		d := &debts{
			area: area, views: views, rc: rc, frame: design.Read(ctx, area.Frame), next: design.NewShared[string](),
			planOpening: design.NewShared[*design.Opening](), loansOpening: design.NewShared[*design.Opening](), cardsOpening: design.NewShared[*design.Opening](),
		}
		return h.Fragment(design.Page(ctx, design.PageOpts{
			Title:    kit.Msg("web.debt.title"),
			Main:     &widgets.Action{ID: "pay", Label: kit.Msg("web.debt.pay"), OnClick: func() { rc.Navigate(d.next.Peek()) }},
			MainWhen: func(t *rx.Track) bool { return d.next.Get(t) != "" },
			MoreFn:   design.Field(d.frame, more),
			OnMore:   d.chosen,
			Keys: map[string]func(){design.KeyAdd: func() {
				if f, ok := d.frame.Get(rx.Untracked()); ok && f.CanEdit {
					rc.Navigate(addDebt)
				}
			}},
			ViewOnly: func(t *rx.Track) bool { f, ok := d.frame.Get(t); return ok && !f.CanEdit },
			Body:     d.body,
		}), d.drawer(ctx))
	}
}

// more are the rarer actions. A household without debts has a button in the middle of the page.
// Trying things out is for viewers too.
func more(f debt.Frame) []widgets.MenuEntry {
	if !f.HasDebts {
		return nil
	}
	var out []widgets.MenuEntry
	if f.CanEdit {
		out = append(out, widgets.MenuEntry{ID: "add", Label: kit.Msg("web.debt.add")})
	}
	if len(f.Planned) > 1 {
		out = append(out, widgets.MenuEntry{ID: openCombine, Label: kit.Msg("web.debt.combine")})
	}
	return append(out, widgets.MenuEntry{ID: openEstimate, Label: kit.Msg("web.debt.estimate")})
}

func (d *debts) chosen(id string) {
	if id == "add" {
		d.rc.Navigate(addDebt)
		return
	}
	d.rc.SetQuery(openKey, id)
}

// view is the view to show. The plan is the one of the whole household, and stands in for a view
// that does not exist.
func (d *debts) view(t *rx.Track) string {
	switch at := d.rc.Query(t, viewKey); {
	case at == loansView && d.views.Loans != nil, at == cardsView && d.views.Cards != nil:
		return at
	}
	return planView
}

// member chooses whose loans or cards to see. It stands inside the Loans and Cards tab panels so
// switching to or from Plan never moves the tab strip.
func (d *debts) member(ctx context.Context) h.Node {
	return h.Div(h.Data("scope", ""), design.MemberFilter(ctx, d.rc, design.Field(d.frame, func(f debt.Frame) []design.MemberChoice {
		out := make([]design.MemberChoice, len(f.Members))
		for i, m := range f.Members {
			out[i] = design.MemberChoice{ID: m.ID, Name: m.Name}
		}
		return out
	})))
}

func (d *debts) body(ctx context.Context) h.Node {
	canEdit := design.Field(d.frame, func(f debt.Frame) bool { return f.CanEdit })
	return h.Key(canEdit, func(ctx context.Context, canEdit bool) h.Node {
		empty := &widgets.EmptyOpts{Title: kit.Msg("web.debt.empty.title"), Text: kit.Msg("web.debt.empty.text"), HeadingLevel: 2}
		if canEdit {
			empty.Actions = append(empty.Actions, widgets.Action{ID: "add", Label: kit.Msg("web.debt.empty.add"), Href: addDebt})
		}
		empty.Actions = append(empty.Actions, widgets.Action{ID: openEstimate, Label: kit.Msg("web.debt.estimate"), Variant: kit.Ghost, OnClick: func() { d.rc.SetQuery(openKey, openEstimate) }})
		return design.Load(ctx, design.LoadOpts[debt.Frame]{
			Data: d.frame, Lines: 8, EmptyView: empty,
			Empty: func(f debt.Frame) bool { return !f.HasDebts },
			View: func(_ context.Context, frame rx.Getter[debt.Frame]) h.Node {
				return d.tabs(frame)
			},
		})
	})
}

func (d *debts) shown(ctx context.Context, view string) h.Node {
	memberFor := func(want string) func(context.Context) h.Node {
		return func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return d.view(t) == want }, d.member)
		}
	}
	switch view {
	case loansView:
		return stack(ctx,
			memberFor(loansView),
			func(ctx context.Context) h.Node { return design.OpeningPart(ctx, d.loansOpening.Get) },
			func(ctx context.Context) h.Node { return d.views.Loans(ctx, d.rc, d.loansOpening.From(ctx)) },
		)
	case cardsView:
		return stack(ctx,
			memberFor(cardsView),
			func(ctx context.Context) h.Node { return design.OpeningPart(ctx, d.cardsOpening.Get) },
			func(ctx context.Context) h.Node { return d.views.Cards(ctx, d.rc, d.cardsOpening.From(ctx)) },
		)
	}
	return stack(ctx,
		func(ctx context.Context) h.Node { return design.OpeningPart(ctx, d.planOpening.Get) },
		d.plan,
	)
}

// offered says which views there are to switch between: those with such an account, and the one the
// address asks for.
type offered struct{ loans, cards bool }

// tabs are the views, each with content of its own. A view starts afresh: only its name stays in the
// address.
func (d *debts) tabs(frame rx.Getter[debt.Frame]) h.Node {
	return h.Key(func(t *rx.Track) offered {
		f, at := frame(t), d.view(t)
		return offered{loans: d.views.Loans != nil && f.HasLoans || at == loansView, cards: d.views.Cards != nil && f.HasCards || at == cardsView}
	}, func(ctx context.Context, has offered) h.Node {
		tab := func(id, label string) widgets.Tab {
			return widgets.Tab{ID: id, Label: kit.Msg(label), Body: func(ctx context.Context) h.Node { return d.shown(ctx, id) }}
		}
		tabs := []widgets.Tab{tab(planView, "web.debt.view.plan")}
		if has.loans {
			tabs = append(tabs, tab(loansView, "web.debt.view.loans"))
		}
		if has.cards {
			tabs = append(tabs, tab(cardsView, "web.debt.view.cards"))
		}
		if len(tabs) == 1 {
			return d.shown(ctx, planView)
		}
		at := rx.New("")
		rx.WatchSync(ctx, func(t *rx.Track) { at.Set(d.view(t)) })
		return design.Tabs(ctx, widgets.TabsOpts{
			Common: kit.Common{ID: "view"}, Label: kit.Msg("web.debt.views"), Tabs: tabs, Value: at, PanelInset: widgets.TabPanelInsetNone,
			OnChange: func(view string) {
				to := d.rc.Location(rx.Untracked()).Path
				if view != planView {
					to += "?" + url.Values{viewKey: {view}}.Encode()
				}
				d.rc.Navigate(to, router.WithScroll(false))
			},
		})
	})
}

func stack(ctx context.Context, items ...func(context.Context) h.Node) h.Node {
	return design.Stacked(ctx, items...)
}
