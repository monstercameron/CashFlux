// SPDX-License-Identifier: MIT

// Package debt is the page that says what to pay next and when the debts are gone. page.go holds the
// page, look.go what its address asks for, answer.go the sentence at the top, plan.go the plan to try
// and keep, list.go the debts, and copy.go the wording. Loans and credit cards become views of it.
package debt

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

const addDebt = "/accounts?open=" + design.OpenNew

// debts is the page while it is open.
type debts struct {
	area  debt.API
	rc    *router.Context
	frame *design.Data[debt.Frame]
	data  *design.Data[debt.Page]
	do    *design.Command
}

// Page returns the page on the debt area.
func Page(area debt.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		d := &debts{area: area, rc: rc, do: design.NewCommand(ctx), frame: design.Read(ctx, area.Frame), data: design.ReadBy(ctx, asked(rc), area.Page)}
		return design.Page(ctx, design.PageOpts{
			Title:    kit.Msg("web.debt.title"),
			Main:     &widgets.Action{ID: "pay", Label: kit.Msg("web.debt.pay"), OnClick: func() { rc.Navigate(payHref(d.data.Peek().Answer.Next)) }},
			MainWhen: design.Field(d.data, func(p debt.Page) bool { return p.CanEdit && !p.Trying && p.Answer.Next.AccountID != "" }),
			MoreFn:   design.Field(d.frame, more),
			OnMore:   func(string) { rc.Navigate(addDebt) },
			ViewOnly: func(t *rx.Track) bool { f, ok := d.frame.Get(t); return ok && !f.CanEdit },
			Opening:  func(t *rx.Track) *design.Opening { return d.opening(ctx, t) },
			Body:     d.body,
		})
	}
}

// more are the rarer actions. A household without debts has a button in the middle of the page.
func more(f debt.Frame) []widgets.MenuEntry {
	if !f.CanEdit || !f.HasDebts {
		return nil
	}
	return []widgets.MenuEntry{{ID: "add", Label: kit.Msg("web.debt.add")}}
}

func (d *debts) body(ctx context.Context) h.Node {
	return h.Key(design.Field(d.frame, func(f debt.Frame) bool { return f.CanEdit }), func(ctx context.Context, canEdit bool) h.Node {
		empty := &widgets.EmptyOpts{Title: kit.Msg("web.debt.empty.title"), Text: kit.Msg("web.debt.empty.text"), HeadingLevel: 2}
		if canEdit {
			empty.Actions = []widgets.Action{{ID: "add", Label: kit.Msg("web.debt.empty.add"), Href: addDebt}}
		}
		return design.Load(ctx, design.LoadOpts[debt.Frame]{
			Data: d.frame, Lines: 8, EmptyView: empty,
			Empty: func(f debt.Frame) bool { return !f.HasDebts },
			View: func(ctx context.Context, _ rx.Getter[debt.Frame]) h.Node {
				return design.Load(ctx, design.LoadOpts[debt.Page]{Data: d.data, Lines: 8, View: d.view})
			},
		})
	})
}

// parts says which panels there are to draw.
type parts struct{ plan, list bool }

// view is the plan beside the debts, or above them where there is no room.
func (d *debts) view(_ context.Context, page rx.Getter[debt.Page]) h.Node {
	return h.Key(func(t *rx.Track) parts {
		p := page(t)
		return parts{plan: p.Plan != nil, list: len(p.Planned.Rows)+len(p.Outside.Rows) > 0}
	}, func(ctx context.Context, has parts) h.Node {
		var main []func(context.Context) h.Node
		if has.plan {
			main = append(main, func(ctx context.Context) h.Node { return d.plan(ctx, page) })
		}
		if has.list {
			main = append(main, func(ctx context.Context) h.Node { return d.list(ctx, page) })
		}
		if len(main) == 0 {
			return h.Fragment()
		}
		items := []func(context.Context) h.Node{func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{
				Grid: true, Responsive: widgets.ResponsiveColumns{Base: 1, MD: 1, LG: len(main)}, Items: main,
			})
		}}
		if has.plan {
			items = append(items, how)
		}
		return widgets.Stack(ctx, widgets.StackOpts{Items: items})
	})
}
