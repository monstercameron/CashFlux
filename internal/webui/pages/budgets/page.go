// SPDX-License-Identifier: MIT

// Package budgets is the page that says what is left to spend. page.go holds the page, look.go
// what its address asks for, list.go the budgets, flex.go the method with one amount, plan.go the
// panel that compares the plan with the income, savings.go the saving accounts and copy.go the
// wording.
package budgets

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// plan is the page while it is open.
type plan struct {
	area   budgets.API
	rc     *router.Context
	kernel *kernel.Kernel
	data   *design.Data[budgets.Page]
	do     *design.Command
}

// Page returns the page on the budgets area.
func Page(area budgets.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		p := &plan{area: area, rc: rc, kernel: design.Use(ctx).Kernel, do: design.NewCommand(ctx)}
		p.data = design.ReadBy(ctx, p.view, area.Page)
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Title:    kit.Msg("web.budgets.title"),
				Scope:    p.scope,
				ViewOnly: func(*rx.Track) bool { return !p.canEdit() },
				Body:     p.month,
			}),
			p.drawer(ctx),
		)
	}
}

func (p *plan) canEdit() bool { return p.kernel.Allows(kernel.EditRecords) }

// scope steps through the months.
func (p *plan) scope(ctx context.Context) h.Node { return design.Period(ctx, p.rc, p.period()) }

// month is the evidence for one month.
func (p *plan) month(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[budgets.Page]{Data: p.data, Lines: 8, View: func(ctx context.Context, page rx.Getter[budgets.Page]) h.Node {
		flex := func(t *rx.Track) bool { return page(t).Pool != nil }
		return h.IfElse(flex,
			func(ctx context.Context) h.Node { return p.flex(ctx, page) },
			func(ctx context.Context) h.Node {
				return stack(ctx,
					func(ctx context.Context) h.Node { return p.list(ctx, page) },
					func(ctx context.Context) h.Node { return p.panel(ctx, page) },
					func(ctx context.Context) h.Node { return unbudgeted(ctx, page) })
			})
	}})
}

// stack puts parts of the page under each other.
func stack(ctx context.Context, parts ...func(context.Context) h.Node) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: parts})
}
