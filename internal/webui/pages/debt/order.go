// SPDX-License-Identifier: MIT

package debt

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// order shows the two orders as cards with what each of them leads to.
func (p *plan) order(ctx context.Context, page rx.Getter[debt.Page]) h.Node {
	orders := func(t *rx.Track) (out []debt.OrderResult, chosen debt.Order) {
		if plan := page(t).Plan; plan != nil {
			return plan.Orders, plan.Edit.By
		}
		return nil, ""
	}
	return design.Panel(ctx, widgets.PanelOpts{
		Common: kit.Common{ID: "orders", Attrs: []h.Item{h.Data("screen", "")}}, Title: kit.Msg("web.debt.order"), HeadingLevel: 2,
		Body: func(ctx context.Context) h.Node {
			by := rx.New("")
			rx.WatchSync(ctx, func(t *rx.Track) { _, chosen := orders(t); by.Set(string(chosen)) })
			return h.Div(h.Data("screen", ""), kit.RadioGroup(ctx, kit.RadioGroupOpts{
				Common: kit.Common{ID: "order"}, Legend: kit.Msg("web.debt.order.legend"), Layout: kit.RadioCards, CardColumns: 2, Value: by,
				OptionsFn: func(t *rx.Track) []kit.Option {
					results, _ := orders(t)
					out := make([]kit.Option, len(results))
					for i, result := range results {
						out[i] = kit.Option{Value: string(result.By), Label: kit.Msg("web.debt.order." + string(result.By)), Description: leadsTo(result)}
					}
					return out
				},
				OnChange: func(order string) { design.SetWord(p.rc, orderKey, order) },
			}))
		},
	})
}

func leadsTo(order debt.OrderResult) kit.Text {
	if !order.Ends {
		return kit.Msg("web.debt.order.never")
	}
	return kit.Msg("web.debt.order.says", i18n.Str("month", design.Month(order.Done)), i18n.Str("interest", design.Whole(order.Interest)))
}
