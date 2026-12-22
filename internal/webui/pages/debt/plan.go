// SPDX-License-Identifier: MIT

package debt

import (
	"context"
	"fmt"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// plan is where an amount and an order are tried out. What they lead to stands above the controls,
// where no thumb and no keypad covers it.
func (d *debts) plan(ctx context.Context, page rx.Getter[debt.Page]) h.Node {
	now := func(t *rx.Track) debt.Plan {
		if plan := page(t).Plan; plan != nil {
			return *plan
		}
		return debt.Plan{}
	}
	return widgets.Panel(ctx, widgets.PanelOpts{
		Common: kit.Common{ID: "plan"}, Title: kit.Msg("web.debt.plan"), HeadingLevel: 2,
		Body: func(ctx context.Context) h.Node {
			moving := rx.New(resting)
			shown := func(t *rx.Track) debt.Stop {
				plan := now(t)
				if at := moving.Get(t); at != resting && at < len(plan.Stops) {
					return plan.Stops[at]
				}
				return plan.Chosen
			}
			return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
				func(context.Context) h.Node { return result(shown) },
				func(context.Context) h.Node { return d.amount(now, moving) },
				func(context.Context) h.Node { return d.order(now) },
				func(context.Context) h.Node { return interest(now) },
				func(context.Context) h.Node { return d.keep(page) },
			}})
		},
	})
}

// result says what the extra amount does. It is read out when it changes.
func result(stop rx.Getter[debt.Stop]) h.Node {
	return h.P(ds.Prose, h.Data("result", ""), h.Aria("live", "polite"), h.Aria("atomic", "true"),
		h.Key(func(t *rx.Track) string { return fmt.Sprint(stop(t)) }, func(ctx context.Context, _ string) h.Node {
			return h.Fragment(outcome(ctx, stop(rx.Untracked())).Nodes(ctx))
		}))
}

func outcome(ctx context.Context, stop debt.Stop) design.Sentence {
	extra := design.Figure("extra", design.AmountText(stop.Extra), design.Plain)
	saved := design.Figure("saved", design.AmountText(stop.Saves), design.Good)
	sooner := design.Figure("span", span(ctx, stop.By), design.Good)
	switch {
	case stop.Extra.IsZero() && stop.Effect == debt.Sooner:
		return design.Say("web.debt.more.none", month(stop.Done), sooner, saved)
	case stop.Extra.IsZero() && stop.Effect == debt.Still:
		return design.Say("web.debt.more.never")
	case stop.Extra.IsZero():
		return design.Say("web.debt.more.start", month(stop.Done))
	case stop.Effect == debt.Sooner && stop.Saves.IsZero():
		return design.Say("web.debt.more.free", extra, month(stop.Done), sooner)
	case stop.Effect == debt.Sooner:
		return design.Say("web.debt.more.sooner", extra, month(stop.Done), sooner, saved)
	case stop.Effect == debt.Cheaper:
		return design.Say("web.debt.more.cheaper", extra, saved)
	case stop.Effect == debt.Ends:
		return design.Say("web.debt.more.ends", extra, month(stop.Done))
	case stop.Effect == debt.Still:
		return design.Say("web.debt.more.still", extra)
	}
	return design.Say("web.debt.more.same", extra)
}

// order shows the two orders as cards with what each of them leads to.
func (d *debts) order(plan rx.Getter[debt.Plan]) h.Node {
	return h.If(func(t *rx.Track) bool { return len(plan(t).Orders) > 0 }, func(ctx context.Context) h.Node {
		by := rx.New("")
		rx.WatchSync(ctx, func(t *rx.Track) { by.Set(string(plan(t).Edit.By)) })
		return kit.RadioGroup(ctx, kit.RadioGroupOpts{
			Common: kit.Common{ID: "order"}, Legend: kit.Msg("web.debt.order"), Layout: kit.RadioCards, CardColumns: 2, Value: by,
			OptionsFn: func(t *rx.Track) []kit.Option {
				var out []kit.Option
				for _, order := range plan(t).Orders {
					out = append(out, kit.Option{Value: string(order.By), Label: kit.Msg("web.debt.order." + string(order.By)), Description: leadsTo(order)})
				}
				return out
			},
			OnChange: func(order string) { d.try(orderKey, order) },
		})
	})
}

func leadsTo(order debt.OrderResult) kit.Text {
	if !order.Ends {
		return kit.Msg("web.debt.order.never")
	}
	return kit.Msg("web.debt.order.says", i18n.Str("month", design.Month(order.Done)), i18n.Str("interest", design.AmountText(order.Interest)))
}

func interest(plan rx.Getter[debt.Plan]) h.Node {
	return h.If(func(t *rx.Track) bool { return plan(t).Interest.IsPositive() }, func(ctx context.Context) h.Node {
		return h.P(ds.Muted, h.Text(func(t *rx.Track) string {
			p := plan(t)
			return i18n.T(ctx, "web.debt.interest", i18n.Str("interest", design.AmountText(p.Interest)), i18n.Str("monthly", design.AmountText(p.Monthly)))
		}))
	})
}

// keep offers to save what is tried, or to leave it. It stands last, so that nothing moves when it
// comes.
func (d *debts) keep(page rx.Getter[debt.Page]) h.Node {
	return h.If(func(t *rx.Track) bool { return page(t).Trying }, func(ctx context.Context) h.Node {
		items := []func(context.Context) h.Node{func(ctx context.Context) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "back"}, Label: kit.Msg("web.debt.back"), Variant: kit.Ghost, OnClick: d.goBack})
		}}
		if page(rx.Untracked()).CanEdit {
			items = append([]func(context.Context) h.Node{func(ctx context.Context) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "keep"}, Label: kit.Msg("web.debt.keep"), Busy: d.do.IsBusy, OnClick: d.save})
			}}, items...)
		}
		return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Items: items})
	})
}

func (d *debts) save() {
	plan := d.data.Peek().Plan
	if plan == nil {
		return
	}
	edit := plan.Edit
	d.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return d.area.SetPlan(ctx, edit) },
		Done: kit.Msg("web.debt.kept"),
		Then: func(kernel.Receipt) { d.goBack() },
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
			return widgets.Stack(ctx, widgets.StackOpts{Items: items})
		},
	})
}
