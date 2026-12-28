// SPDX-License-Identifier: MIT

package planning

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// purchaseAhead draws the cash of the coming weeks with the purchase, and lighter without it. The
// fields are its control, so they stay where they are while there is nothing to draw.
func purchaseAhead(buy rx.Getter[planning.Purchase], control func(context.Context) h.Node) func(context.Context) h.Node {
	ahead := func(t *rx.Track) planning.Ahead {
		if a := buy(t).Ahead; a != nil {
			return *a
		}
		return planning.Ahead{}
	}
	return func(ctx context.Context) h.Node {
		return design.Showpiece(ctx, design.ShowpieceOpts{
			ID: "ahead", Title: kit.Fn(func(t *rx.Track) string { return aheadTitle(ctx, buy(t)) }), Control: control,
			Picture: design.LinePicture(design.LineOpts{
				Start: func(t *rx.Track) money.Money { return ahead(t).Start },
				Line:  func(t *rx.Track) []design.DayAmount { return design.DayAmounts(ahead(t).After) },
				Other: func(t *rx.Track) []design.DayAmount { return design.DayAmounts(ahead(t).Days) },
				Name:  kit.Msg("web.planning.ahead.with"), OtherName: kit.Msg("web.planning.ahead.without"),
				Mark:  func(t *rx.Track) *design.LineMark { return aheadMark(ctx, buy(t)) },
				Drops: func(t *rx.Track) []design.LineDrop { return aheadDrops(ctx, buy(t)) },
				Today: func(t *rx.Track) time.Time { return buy(t).Today },
			}),
			Note:    rx.Const([]design.Sentence{say("ahead.counts")}),
			Empty:   &widgets.EmptyOpts{Title: kit.Fn(func(t *rx.Track) string { return aheadEmpty(ctx, buy(t)) }), HeadingLevel: 3},
			IsEmpty: func(t *rx.Track) bool { return buy(t).Ahead == nil },
		})
	}
}

func aheadTitle(ctx context.Context, b planning.Purchase) string {
	if b.Ahead == nil {
		return msg(ctx, "buy.fields")
	}
	return msg(ctx, "ahead", i18n.Str("amount", whole(b.Ahead.Low.Amount)), i18n.Str("day", design.OnDay(ctx, b.Ahead.Low.Day, b.Today)))
}

// aheadEmpty says how to get a picture. There is one for a purchase now.
func aheadEmpty(ctx context.Context, b planning.Purchase) string {
	if b.Price == nil {
		return msg(ctx, "ahead.price")
	}
	return msg(ctx, "ahead.later")
}

// aheadDrops are the purchase itself, and what comes in and goes out without it.
func aheadDrops(ctx context.Context, b planning.Purchase) []design.LineDrop {
	if b.Ahead == nil || b.Price == nil {
		return nil
	}
	return append([]design.LineDrop{{Day: b.Today, Name: msg(ctx, "ahead.purchase"), Amount: *b.Price}}, drops(ctx, b.Today, b.Ahead.Moves)...)
}

// aheadMark is the lowest day with the purchase.
func aheadMark(ctx context.Context, b planning.Purchase) *design.LineMark {
	if b.Ahead == nil {
		return nil
	}
	low, tone := b.Ahead.Low, design.Plain
	if b.Ahead.Touches != nil {
		tone = design.Watch
	}
	return &design.LineMark{Day: low.Day, Tone: tone, Text: msg(ctx, "cash.mark.low", i18n.Str("amount", whole(low.Amount)), i18n.Str("day", design.OnDay(ctx, low.Day, b.Today)))}
}

// touched says what goes short when the purchase is made now, and nothing when the answer is no and
// it goes short without the purchase too.
func touched(ctx context.Context, b planning.Purchase) []design.Sentence {
	if b.Ahead == nil || b.Ahead.Touches == nil {
		return nil
	}
	what := b.Ahead.Touches
	kind, fits := string(what.Kind), b.State == planning.PurchaseFits
	if what.Kind == planning.TouchedGoal && what.Name == "" {
		kind = "goals"
	}
	short := amount("amount", what.Short)
	switch {
	case fits:
		kind, short = "buy.but."+kind, figure("amount", what.Short, design.Watch)
		if what.Already {
			kind += ".already"
		}
	case what.Already:
		return nil
	default:
		kind = "touches." + kind
	}
	return []design.Sentence{say(kind, short, design.Word("name", what.Name), design.Word("day", design.OnDay(ctx, what.Day, b.Today)))}
}
