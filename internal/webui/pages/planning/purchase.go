// SPDX-License-Identifier: MIT

package planning

import (
	"context"
	"net/url"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// wish is what the fields hold.
type wish struct {
	Price *money.Money
	Month string
}

// purchase answers whether something can be paid for.
func (p *planner) purchase(ctx context.Context) h.Node {
	asked := func(t *rx.Track) planning.PurchaseTry {
		return planning.PurchaseTry{Price: p.rc.Query(t, amountKey), Month: readMonth(p.rc.Query(t, monthKey))}
	}
	data := design.ReadBy(ctx, asked, p.area.Purchase)
	return h.Fragment(play(ctx, p, scene[planning.Purchase]{
		data: data, opening: purchaseOpening, lines: 6,
		canEdit: func(b planning.Purchase) bool { return b.CanEdit },
		kind:    func(b planning.Purchase) string { return parts(string(b.State), len(b.Missing) > 0) },
		body: func(ctx context.Context, kind string, buy rx.Getter[planning.Purchase]) h.Node {
			switch kind {
			case string(planning.PurchaseNoAccount):
				return p.nothingYet(ctx, "empty", addAccount)
			case nothing:
				return h.Fragment()
			}
			return column(ctx, purchaseAhead(buy, func(context.Context) h.Node { return p.wished(buy) }),
				func(context.Context) h.Node {
					return h.If(func(t *rx.Track) bool { return len(buy(t).Lines) > 0 }, purchaseSum(buy))
				})
		},
	}), p.basis(ctx, func(ctx context.Context) []design.Section {
		return paceSections(ctx, "basis.debts.spent", func(t *rx.Track) *planning.Pace { b, _ := data.Get(t); return b.Pace })
	}))
}

// wished draws the form anew when another month is the first to choose. What was typed is in the address.
func (p *planner) wished(buy rx.Getter[planning.Purchase]) h.Node {
	first := func(t *rx.Track) string {
		if months := buy(t).Months; len(months) > 0 {
			return writeMonth(months[0])
		}
		return ""
	}
	return h.Key(first, func(ctx context.Context, _ string) h.Node { return p.wish(ctx, buy(rx.Untracked())) })
}

// wish asks for the price and the month. Both go into the address, which asks the kernel.
func (p *planner) wish(ctx context.Context, buy planning.Purchase) h.Node {
	currency := buy.Free.Amount.Currency
	return design.Worksheet(ctx, design.WorksheetOpts[wish]{
		OnPage: true,
		Start:  wish{Price: buy.Price, Month: writeMonth(buy.Month)},
		Fields: func(model *validate.TypedForm[wish]) []widgets.FormField[wish] {
			return []widgets.FormField[wish]{
				design.AmountInput(model, widgets.Field{Name: "price", Label: kit.Msg("web.planning.buy.price")},
					func(w wish) *money.Money { return w.Price }, func(w *wish, v *money.Money) { w.Price = v }, func(wish) string { return currency }),
				design.ChoiceInput(model, widgets.Field{Name: "month", Label: kit.Msg("web.planning.buy.when")},
					func(w wish) string { return w.Month }, func(w *wish, v string) { w.Month = v }, monthOptions(ctx, buy.Months)),
			}
		},
		Result: func(_ context.Context, w wish) ([]design.Sentence, error) {
			if w.Price != nil && !w.Price.IsPositive() {
				p.try(viewPurchase, map[string]string{amountKey: "", monthKey: w.Month})
				return nil, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "price", Code: planning.ProblemAmountZero}}}
			}
			return nil, nil
		},
		Tried: func(w wish) {
			if w.Price != nil && !w.Price.IsPositive() {
				p.try(viewPurchase, map[string]string{amountKey: "", monthKey: w.Month})
				return
			}
			p.try(viewPurchase, map[string]string{amountKey: decimal(w.Price), monthKey: w.Month})
		},
		OnUnread: func() {
			p.try(viewPurchase, map[string]string{amountKey: "", monthKey: p.rc.PeekQuery(monthKey)})
		},
	})
}

func monthOptions(ctx context.Context, months []time.Time) []kit.Option {
	options := []kit.Option{{Label: kit.Msg("web.planning.buy.whenNow")}}
	for _, m := range months {
		options = append(options, kit.Option{Value: writeMonth(m), Label: design.LiveText(ctx, func() string { return design.Month(m) })})
	}
	return options
}

func purchaseOpening(ctx context.Context, b planning.Purchase) *design.Opening {
	if b.State == planning.PurchaseNoAccount {
		return withoutRate(ctx, b.CanEdit, b.Missing)
	}
	var save []widgets.Action
	short := b.State == planning.PurchaseLater || b.State == planning.PurchaseNever || b.State == planning.PurchaseNotNow
	if short && b.CanEdit {
		values := url.Values{design.OpenKey: {design.OpenNew}, amountKey: {decimal(b.Price)}}
		target := b.By
		if target.IsZero() {
			target = b.Month
		}
		if !target.IsZero() {
			values.Set("by", writeMonth(target))
		}
		save = append(save, widgets.Action{ID: "goal", Label: kit.Msg("web.planning.buy.goal"),
			Href: "/goals?" + values.Encode()})
	}
	return &design.Opening{Answer: partial(ctx, append(purchaseAnswer(ctx, b), touched(ctx, b)...), b.Missing), Links: links(ctx, b.CanEdit, b.Missing, save...)}
}

func purchaseAnswer(ctx context.Context, b planning.Purchase) []design.Sentence {
	until, asked := design.Word("day", design.Day(ctx, b.Until, b.Today)), month("month", b.Month)
	ready := design.Word("day", on(ctx, b.Ready, b.Today))
	now := b.Month.IsZero()
	switch b.State {
	case planning.PurchaseNoPrice:
		return freeNow(b, until)
	case planning.PurchaseFits:
		if b.Ahead != nil && b.Ahead.Touches != nil {
			return nil // touched says it
		}
		if now {
			return []design.Sentence{say("buy.now", figure("amount", b.Left, design.Plain), until)}
		}
		return []design.Sentence{say("buy.fits", figure("amount", b.Left, design.Plain), asked)}
	case planning.PurchaseNotNow:
		return []design.Sentence{say("buy.short", figure("amount", b.Short, design.Watch)), say("noPace", ready)}
	case planning.PurchaseNoPace:
		return []design.Sentence{say("noPace", ready), say("noPace.now")}
	}
	if b.Sooner != nil {
		return sooner(b, until)
	}
	short := []design.Sentence{say("buy.short", figure("amount", b.Short, design.Watch))}
	if !now {
		short = []design.Sentence{say("buy.shortThen", figure("amount", b.Short, design.Watch), asked)}
	}
	if b.State == planning.PurchaseLater {
		return append(short, say("buy.by", design.Figure("month", design.Month(b.By), design.Plain)))
	}
	debts := paysDebts(*b.Pace) && b.Pace.Before.IsPositive()
	if debts && b.Stuck == planning.StuckOverspent {
		return append(short, say("buy.never.debts", amount("amount", b.Pace.Before), amount("debts", *b.Pace.Debts)))
	}
	short = append(short, say("buy.never."+string(b.Stuck), amount("amount", absMoney(b.Pace.Kept))))
	if debts {
		short = append(short, usualMonth(*b.Pace))
	}
	return short
}

// sooner says that the price fits now, or in an earlier month, and why it does not in the month asked for.
func sooner(b planning.Purchase, until design.Part) []design.Sentence {
	left, short, asked := figure("left", b.Sooner.Left, design.Plain), amount("amount", b.Short), month("month", b.Month)
	out := []design.Sentence{say("buy.sooner.now", left, until, short, asked)}
	if !b.Sooner.Month.IsZero() {
		out = []design.Sentence{say("buy.sooner", left, month("first", b.Sooner.Month), short, asked)}
	}
	switch {
	case b.State == planning.PurchaseLater:
		return append(out, say("buy.again", month("month", b.By)))
	case paysDebts(*b.Pace) && b.Pace.Before.IsPositive():
		return append(out, usualMonth(*b.Pace))
	}
	return append(out, say("buy.less."+string(b.Stuck), amount("amount", absMoney(b.Pace.Kept))))
}

// paysDebts is false as well when Debts puts back interest that was spent and not paid.
func paysDebts(p planning.Pace) bool { return p.Debts != nil && p.Debts.IsPositive() }

// usualMonth names what a usual month keeps with the figure of Year ahead, and what goes out of it
// before it can be spent.
func usualMonth(p planning.Pace) design.Sentence {
	if !paysDebts(p) {
		return say("buy.pace", amount("amount", p.Before))
	}
	return say("buy.pace.debts", amount("amount", p.Before), amount("debts", *p.Debts))
}

// freeNow says what there is to spend before anybody names a price.
func freeNow(b planning.Purchase, until design.Part) []design.Sentence {
	answer := say("buy.none", figure("amount", b.Free.Amount, design.Plain), until)
	switch {
	case b.Overspent != nil:
		answer = say("buy.overspent", figure("amount", *b.Overspent, design.Bad), until)
	case b.Free.Amount.IsZero():
		answer = say("buy.noneLeft", until)
	}
	if b.Pace == nil || !b.Pace.Before.IsPositive() {
		return []design.Sentence{answer}
	}
	return []design.Sentence{answer, usualMonth(*b.Pace)}
}

// purchaseSum shows how the answer adds up. Its last line is the result.
func purchaseSum(buy rx.Getter[planning.Purchase]) func(context.Context) h.Node {
	result := func(t *rx.Track) planning.Line {
		if lines := buy(t).Lines; len(lines) > 0 {
			return lines[len(lines)-1]
		}
		return planning.Line{}
	}
	return func(ctx context.Context) h.Node {
		return design.KeyFigure(ctx, design.KeyFigureOpts{
			Title: kit.Msg("web.planning.sum"), Said: true,
			Figure: func(t *rx.Track) kernel.Total { return kernel.Total{Amount: result(t).Amount, Missing: buy(t).Missing} },
			Sum: kit.Fn(func(t *rx.Track) string {
				if kind := result(t).Kind; kind != "" {
					return msg(ctx, "sum."+string(kind))
				}
				return ""
			}),
			Rows: func(t *rx.Track) []design.Row { return purchaseRows(ctx, buy(t).Lines) },
		})
	}
}

// purchaseRows are the lines before the result. The subtotal is left out: it is not added.
func purchaseRows(ctx context.Context, lines []planning.Line) []design.Row {
	var out []design.Row
	for _, line := range lines[:max(len(lines)-1, 0)] {
		switch line.Kind {
		case planning.LineHave:
		case planning.LineDebts:
			key := "sum.debts"
			if line.Amount.IsPositive() {
				key = "sum.interest"
			}
			out = append(out, term(string(line.Kind), msg(ctx, key), line.Amount, true))
		case planning.LineUsual:
			out = append(out, term(string(line.Kind), plural(ctx, "sum.usual", line.Months), line.Amount, true))
		case planning.LineFree:
			free := term(string(line.Kind), msg(ctx, "sum.free"), line.Amount, false)
			free.Detail = msg(ctx, "sum.free.why")
			out = append(out, free)
		default:
			out = append(out, term(string(line.Kind), msg(ctx, "sum."+string(line.Kind)), line.Amount, true))
		}
	}
	return out
}
