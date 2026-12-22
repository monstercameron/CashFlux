// SPDX-License-Identifier: MIT

package debt

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// plan is the view of the plan while it is shown.
type plan struct {
	*debts
	data *design.Data[debt.Page]
	do   *design.Command
}

func (d *debts) plan(ctx context.Context) h.Node {
	p := &plan{debts: d, data: design.ReadBy(ctx, asked(d.rc), d.area.Page), do: design.NewCommand(ctx)}
	rx.WatchSync(ctx, func(t *rx.Track) {
		// While another plan is tried, keeping it is the one thing to press.
		now, ok := p.data.Get(t)
		if ok && now.CanEdit && !now.Trying && now.Answer.Next.AccountID != "" {
			d.next.Set(payHref(now.Answer.Next))
			return
		}
		d.next.Set("")
	})
	rx.OnCleanup(ctx, func() { d.next.Set("") })
	return design.Load(ctx, design.LoadOpts[debt.Page]{Data: p.data, Lines: 8, View: p.body})
}

// parts says which panels there are to draw.
type parts struct{ road, orders, list bool }

func (p *plan) body(_ context.Context, page rx.Getter[debt.Page]) h.Node {
	return h.Key(func(t *rx.Track) parts {
		now := page(t)
		return parts{road: now.Plan != nil, orders: now.Plan != nil && len(now.Plan.Orders) > 0, list: len(now.Planned.Rows)+len(now.Outside.Rows) > 0}
	}, func(ctx context.Context, has parts) h.Node {
		items := []func(context.Context) h.Node{func(ctx context.Context) h.Node {
			return design.OpeningPart(ctx, func(t *rx.Track) *design.Opening { return opening(ctx, page(t)) })
		}}
		if has.road {
			items = append(items, func(ctx context.Context) h.Node { return p.road(ctx, page) })
		}
		list := func(ctx context.Context) h.Node { return p.list(ctx, page) }
		aside := func(ctx context.Context) h.Node {
			if !has.orders {
				return how(ctx)
			}
			return h.Fragment(p.order(ctx, page), how(ctx))
		}
		switch {
		case has.road && has.list:
			items = append(items, func(ctx context.Context) h.Node { return design.Beside(ctx, list, aside) })
		case has.list:
			items = append(items, list)
		}
		return stack(ctx, items...)
	})
}

// how says what the figures assume, for the few who ask.
func how(ctx context.Context) h.Node {
	return kit.Disclosure(ctx, kit.DisclosureOpts{
		Common: kit.Common{ID: "how"}, Summary: kit.Msg("web.debt.how"), Quiet: true,
		Body: func(ctx context.Context) h.Node {
			var items []func(context.Context) h.Node
			for _, key := range []string{"same", "now", "order", "minimums"} {
				items = append(items, func(ctx context.Context) h.Node { return h.P(ds.Prose, kit.Msg("web.debt.how."+key).Node(ctx)) })
			}
			return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: items})
		},
	})
}
