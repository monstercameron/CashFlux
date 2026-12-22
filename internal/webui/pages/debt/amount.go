// SPDX-License-Identifier: MIT

package debt

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// resting means that the thumb of the slider is not being moved.
const resting = -1

// scale is what the slider and the field are built for. They are built anew when it changes.
type scale struct {
	stops    int
	currency string
}

// amount is the slider with the amounts worth offering, and a field for any other. While the thumb
// moves, moving says which amount it is over; the address follows when it is let go.
func (d *debts) amount(plan rx.Getter[debt.Plan], moving *rx.Signal[int]) h.Node {
	return h.Key(func(t *rx.Track) scale {
		p := plan(t)
		return scale{stops: len(p.Stops), currency: p.Minimums.Currency}
	}, func(ctx context.Context, s scale) h.Node {
		at, minor := rx.New(0.0), rx.New(int64(0))
		rx.WatchSync(ctx, func(t *rx.Track) {
			p := plan(t)
			at.Set(float64(p.At))
			minor.Set(p.Chosen.Extra.Amount)
			moving.Set(resting)
		})
		items := []func(context.Context) h.Node{func(ctx context.Context) h.Node { return d.other(ctx, plan, minor, s.currency) }}
		if s.stops > 1 {
			items = append([]func(context.Context) h.Node{func(ctx context.Context) h.Node { return d.slider(ctx, plan, at, moving, s.stops) }}, items...)
		}
		return widgets.Stack(ctx, widgets.StackOpts{Items: items})
	})
}

func (d *debts) slider(ctx context.Context, plan rx.Getter[debt.Plan], at *rx.Signal[float64], moving *rx.Signal[int], stops int) h.Node {
	return kit.Slider(ctx, kit.SliderOpts{
		Common: kit.Common{ID: "extra"}, Value: at, Max: float64(stops - 1), Step: 1,
		Label: kit.Fn(func(t *rx.Track) string {
			return i18n.T(ctx, "web.debt.more.slider", i18n.Str("minimums", design.AmountText(plan(t).Minimums)))
		}),
		Format: func(place float64) string {
			p := plan(rx.Untracked())
			if int(place) == p.At || int(place) >= len(p.Stops) {
				return design.AmountText(p.Chosen.Extra)
			}
			return design.AmountText(p.Stops[int(place)].Extra)
		},
		OnInput: func(place float64) { moving.Set(int(place)) },
		OnChange: func(place float64) {
			if offered := plan(rx.Untracked()).Stops; int(place) < len(offered) {
				d.try(extraKey, decimal(offered[int(place)].Extra))
			}
		},
	})
}

// other takes any amount. One below zero is put back to the amount before it.
func (d *debts) other(ctx context.Context, plan rx.Getter[debt.Plan], minor *rx.Signal[int64], code string) h.Node {
	return kit.CurrencyField(ctx, kit.CurrencyFieldOpts{
		Common: kit.Common{ID: "amount"}, Label: kit.Msg("web.debt.more.other"), Value: minor,
		Currency: code, Scale: uint8(currency.Decimals(code)),
		OnChange: func(typed int64) {
			extra := plan(rx.Untracked()).Chosen.Extra
			before := extra.Amount
			if extra.Amount = typed; extra.IsNegative() {
				minor.Set(before)
				return
			}
			d.try(extraKey, decimal(extra))
		},
	})
}
