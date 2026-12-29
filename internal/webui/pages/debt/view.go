// SPDX-License-Identifier: MIT

package debt

import (
	"context"
	"sync"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// plan is the view of the plan while it is shown.
type plan struct {
	*debts
	data        *design.Data[debt.Page]
	do          *design.Command
	invalid     *rx.Signal[bool]
	amountWrap  *h.ElRef
	focusAmount *rx.Signal[bool]

	extraMu      sync.Mutex
	pendingExtra *money.Money
	pendingSeq   uint64
	lastSent     *money.Money
}

func (p *plan) queueExtra(extra money.Money) uint64 {
	p.extraMu.Lock()
	defer p.extraMu.Unlock()
	p.pendingExtra = &extra
	p.pendingSeq++
	return p.pendingSeq
}

func (p *plan) peekExtra() (money.Money, uint64, bool) {
	p.extraMu.Lock()
	defer p.extraMu.Unlock()
	if p.pendingExtra == nil {
		return money.Money{}, 0, false
	}
	return *p.pendingExtra, p.pendingSeq, true
}

func (p *plan) markExtraSent(extra money.Money, seq uint64) bool {
	p.extraMu.Lock()
	defer p.extraMu.Unlock()
	if p.pendingExtra == nil || p.pendingSeq != seq {
		return false
	}
	if p.lastSent != nil && *p.lastSent == extra {
		return false
	}
	p.lastSent = &extra
	return true
}

func (p *plan) clearExtra(seq uint64) {
	p.extraMu.Lock()
	defer p.extraMu.Unlock()
	if seq == 0 || p.pendingSeq == seq {
		p.pendingExtra = nil
		p.lastSent = nil
	}
}

func (p *plan) goBack() {
	p.clearExtra(0)
	p.debts.goBack()
}

func (d *debts) plan(ctx context.Context) h.Node {
	p := &plan{debts: d, data: design.ReadBy(ctx, asked(d.rc), d.area.Page), do: design.NewCommand(ctx), invalid: rx.New(false), amountWrap: &h.ElRef{}, focusAmount: rx.New(false)}
	rx.WatchSync(ctx, func(t *rx.Track) {
		if !p.focusAmount.Get(t) {
			return
		}
		rx.AfterCommit(ctx, func() {
			if p.focusAmount.Peek() {
				if el := p.amountWrap.Find("#amount"); el != nil {
					el.Focus()
				}
				p.focusAmount.Set(false)
			}
		})
	})
	language, say, next := design.Tongue(ctx), d.planOpening.From(ctx), d.next.From(ctx)
	rx.WatchSync(ctx, func(t *rx.Track) {
		_ = language(t)
		// While another plan is tried, keeping it is the one thing to press.
		now, ok := p.data.Get(t)
		if ok && now.CanEdit && !now.Trying && now.Answer.Next.AccountID != "" {
			next(payHref(now.Answer.Next))
		} else {
			next("")
		}
		if ok {
			say(opening(ctx, now))
		} else {
			say(nil)
		}
	})
	return design.Load(ctx, design.LoadOpts[debt.Page]{Data: p.data, Lines: 8, View: p.body})
}

// parts says which panels there are to draw.
type parts struct{ road, orders, list bool }

func (p *plan) body(_ context.Context, page rx.Getter[debt.Page]) h.Node {
	return h.Key(func(t *rx.Track) parts {
		now := page(t)
		return parts{road: now.Plan != nil, orders: now.Plan != nil && len(now.Plan.Orders) > 0, list: len(now.Planned.Rows)+len(now.Outside.Rows) > 0}
	}, func(ctx context.Context, has parts) h.Node {
		var items []func(context.Context) h.Node
		if has.road {
			items = append(items, func(ctx context.Context) h.Node { return p.road(ctx, page) })
		}
		if has.list {
			items = append(items, func(ctx context.Context) h.Node { return p.list(ctx, page) })
		}
		if has.orders {
			items = append(items, func(ctx context.Context) h.Node { return p.order(ctx, page) })
		}
		if has.road {
			items = append(items, how)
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
