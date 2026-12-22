// SPDX-License-Identifier: MIT

package investments

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// buying is a purchase as filled in on the form.
type buying struct {
	ID     string
	Day    time.Time
	Shares *int64
	Paid   *money.Money
	Note   string
}

func buyingOf(p investments.Purchase) buying {
	return buying{ID: p.ID, Day: p.Day, Shares: new(int64(p.Shares)), Paid: &p.Paid, Note: p.Note}
}

func (b buying) purchase(held investments.Holding) investments.Purchase {
	return investments.Purchase{ID: b.ID, HoldingID: held.ID, Day: b.Day, Shares: typed(b.Shares), Paid: amountOr(b.Paid, moneyOf(held)), Note: b.Note}
}

// typed is a number from a field. Nothing is zero, which the kernel refuses where it matters.
func typed(n *int64) investments.Decimal {
	if n == nil {
		return 0
	}
	return investments.Decimal(*n)
}

func amountOr(m *money.Money, currency string) money.Money {
	if m == nil {
		return money.Zero(currency)
	}
	return *m
}

// buy adds a purchase to a holding, or changes one that is there.
func (p *page) buy(ctx context.Context, held investments.Holding, old *investments.Bought) h.Node {
	o := design.EditorOpts[buying]{
		Initial: buying{ID: kernel.NewID(), Day: held.Today}, Close: p.close, Fields: func(m *validate.TypedForm[buying]) []widgets.FormField[buying] { return buyingFields(m, held) },
		SaveLabel: kit.Msg("web.investments.buy.save"), Saved: kit.Msg("web.investments.buy.saved"),
		Save: func(ctx context.Context, b buying) (kernel.Receipt, error) { return p.area.Buy(ctx, b.purchase(held)) },
		Says: func(ctx context.Context, b buying) ([]design.Sentence, error) {
			if b.Shares == nil || b.Paid == nil {
				return nil, nil
			}
			after, err := p.area.PreviewBuy(ctx, b.purchase(held))
			if err != nil {
				return nil, err
			}
			return willHold(ctx, held, after), nil
		},
	}
	if old != nil {
		save := func(stamp kernel.Stamp) func(context.Context, buying) (kernel.Receipt, error) {
			return func(ctx context.Context, b buying) (kernel.Receipt, error) {
				return p.area.EditPurchase(ctx, investments.PurchaseEdit{Purchase: b.purchase(held), Stamp: stamp})
			}
		}
		o.Initial, o.Save = buyingOf(old.Purchase), save(old.Stamp)
		o.SaveLabel, o.Saved = kit.Msg("web.investments.buy.change"), kit.Msg("web.investments.buy.changed")
		o.Reload = func(ctx context.Context) (buying, func(context.Context, buying) (kernel.Receipt, error), error) {
			now, err := p.area.Holding(ctx, held.ID)
			if err != nil {
				return buying{}, nil, err
			}
			bought, ok := purchaseIn(now, old.ID)
			if !ok {
				return buying{}, nil, kernel.ErrNotFound
			}
			return buyingOf(bought.Purchase), save(bought.Stamp), nil
		}
	}
	return design.Editor(ctx, o)
}

func purchaseIn(held investments.Holding, id string) (investments.Bought, bool) {
	i := slices.IndexFunc(held.Purchases, func(b investments.Bought) bool { return b.ID == id })
	if i < 0 {
		return investments.Bought{}, false
	}
	return held.Purchases[i], true
}

func willHold(ctx context.Context, held investments.Holding, after investments.Outcome) []design.Sentence {
	left := figure("shares", howMany(ctx, after.Left, held.Unit))
	if after.Cost == nil {
		return []design.Sentence{design.Say("web.investments.buy.after.noCost", left)}
	}
	return []design.Sentence{design.Say("web.investments.buy.after", left, figure("amount", exact(*after.Cost)))}
}

func buyingFields(m *validate.TypedForm[buying], held investments.Holding) []widgets.FormField[buying] {
	return []widgets.FormField[buying]{
		design.DecimalInput(m, widgets.Field{Name: "shares", Label: kit.Msg("web.investments.form.shares"), Required: true},
			func(b buying) *int64 { return b.Shares }, func(b *buying, v *int64) { b.Shares = v }, investments.DecimalPlaces),
		design.AmountInput(m, widgets.Field{Name: "paid", Label: kit.Msg("web.investments.form.paid"), Help: kit.Msg("web.investments.form.paid.help"), Required: true},
			func(b buying) *money.Money { return b.Paid }, func(b *buying, v *money.Money) { b.Paid = v }, func(buying) string { return moneyOf(held) }),
		design.DayInput(m, widgets.Field{Name: "day", Label: kit.Msg("web.investments.form.day"), Required: true},
			func(b buying) time.Time { return b.Day }, func(b *buying, v time.Time) { b.Day = v }),
		design.TextInput(m, widgets.Field{Name: "note", Label: kit.Msg("web.investments.form.note")},
			func(b buying) string { return b.Note }, func(b *buying, v string) { b.Note = v }),
	}
}

// selling is a sale as filled in on the form. All sells what is there, without typing a number that
// may have eight decimals.
type selling struct {
	ID       string
	All      bool
	Shares   *int64
	Received *money.Money
	Day      time.Time
	Pick     string
}

// sell records a sale. It says what the sale would do before anything is saved.
func (p *page) sell(ctx context.Context, held investments.Holding) h.Node {
	// The kernel refuses the sale when the holding changed since. The drawer has the newest by then,
	// so that a second press sells what the person sees.
	now := func() investments.Holding {
		if loaded := p.opened.Peek(); loaded.holding != nil {
			return *loaded.holding
		}
		return held
	}
	order := func(s selling) investments.Order {
		held := now()
		out := investments.Order{ID: s.ID, HoldingID: held.ID, Day: s.Day, Shares: typed(s.Shares), Received: amountOr(s.Received, moneyOf(held)), Pick: investments.Picking(s.Pick), Stamp: held.Stamp}
		if s.All {
			out.Shares = held.Shares
		}
		return out
	}
	gone := rx.New(false)
	return design.Editor(ctx, design.EditorOpts[selling]{
		Initial:   selling{ID: kernel.NewID(), Day: held.Today, Pick: string(investments.OldestFirst)},
		SaveLabel: kit.Msg("web.investments.one.sell"), Saved: kit.Msg("web.investments.sell.saved"),
		Close: func() {
			if gone.Peek() {
				p.leave(panel{})
				return
			}
			p.close()
		},
		Save: func(ctx context.Context, s selling) (kernel.Receipt, error) {
			receipt, err := p.area.Sell(ctx, order(s))
			gone.Set(err == nil && order(s).Shares == held.Shares)
			return receipt, err
		},
		Says: func(ctx context.Context, s selling) ([]design.Sentence, error) {
			if s.Received == nil || s.Shares == nil && !s.All {
				return nil, nil
			}
			after, err := p.area.PreviewSell(ctx, order(s))
			if err != nil {
				return nil, err
			}
			return wouldSell(ctx, held, after), nil
		},
		Fields: func(m *validate.TypedForm[selling]) []widgets.FormField[selling] { return sellingFields(ctx, m, held) },
	})
}

func sellingFields(ctx context.Context, m *validate.TypedForm[selling], held investments.Holding) []widgets.FormField[selling] {
	word := func(pick investments.Picking) kit.Option {
		return kit.Option{Value: string(pick), Label: kit.Msg("web.investments.sell." + string(pick))}
	}
	return []widgets.FormField[selling]{
		design.SwitchInput(m, widgets.Field{Name: "all", Label: kit.Msg("web.investments.sell.all", i18n.Str("shares", howMany(ctx, held.Shares, held.Unit)))},
			func(s selling) bool { return s.All }, func(s *selling, v bool) { s.All = v }),
		design.DecimalInput(m, widgets.Field{
			Name: "shares", Label: kit.Msg("web.investments.form.shares"), Required: true,
			Hidden: func(t *rx.Track, _ func(string) string) bool { return m.Value(t).All },
		}, func(s selling) *int64 { return s.Shares }, func(s *selling, v *int64) { s.Shares = v }, investments.DecimalPlaces),
		design.AmountInput(m, widgets.Field{Name: "received", Label: kit.Msg("web.investments.sell.received"), Help: kit.Msg("web.investments.sell.received.help"), Required: true},
			func(s selling) *money.Money { return s.Received }, func(s *selling, v *money.Money) { s.Received = v }, func(selling) string { return moneyOf(held) }),
		design.DayInput(m, widgets.Field{Name: "day", Label: kit.Msg("web.investments.form.day"), Required: true},
			func(s selling) time.Time { return s.Day }, func(s *selling, v time.Time) { s.Day = v }),
		design.ChoiceInput(m, widgets.Field{Name: "pick", Label: kit.Msg("web.investments.sell.which")},
			func(s selling) string { return s.Pick }, func(s *selling, v string) { s.Pick = v },
			[]kit.Option{word(investments.OldestFirst), word(investments.DearestFirst), word(investments.NewestFirst)}),
	}
}

// wouldSell says what a sale would bring, for how long the shares were held, and what is left.
func wouldSell(ctx context.Context, held investments.Holding, after investments.Outcome) []design.Sentence {
	out := []design.Sentence{design.Say("web.investments.sell.noCost")}
	if gain := after.Gain; gain != nil {
		key := "web.investments.sell.same"
		switch {
		case gain.IsPositive():
			key = "web.investments.sell.up"
		case gain.IsNegative():
			key = "web.investments.sell.down"
		}
		out[0] = design.Say(key, figure("amount", exact(*gain)))
		if long, short := after.Parts.Long, after.Parts.Short; long != nil && short != nil {
			out = append(out, design.Say("web.investments.sell.split", design.Word("long", design.AmountText(*long)), design.Word("short", design.AmountText(*short))))
		}
	}
	left := design.Say("web.investments.sell.left", design.Word("shares", howMany(ctx, after.Left, held.Unit)))
	if after.Left == 0 {
		left = design.Say("web.investments.sell.nothing")
	}
	return append(out, left, design.Say("web.investments.sell.cash", design.Word("account", held.Account)))
}
