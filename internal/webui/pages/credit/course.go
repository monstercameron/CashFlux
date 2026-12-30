// SPDX-License-Identifier: MIT

package credit

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// course is the picture of the page: what the cards owed together at the end of each month, against
// the share of their limits many lenders like to see.
func course(ctx context.Context, page rx.Getter[credit.Page]) h.Node {
	line := func(pick func(credit.Point) money.Money) rx.Getter[[]design.DayAmount] {
		return func(t *rx.Track) []design.DayAmount {
			var out []design.DayAmount
			for _, point := range page(t).History.Points {
				out = append(out, design.DayAmount{Day: point.Day, Amount: pick(point)})
			}
			return out
		}
	}
	language := design.Tongue(ctx)
	return design.Showpiece(ctx, design.ShowpieceOpts{
		ID:    "cards",
		Title: kit.Fn(func(t *rx.Track) string { _ = language(t); return changed(ctx, page(t)) }),
		Picture: design.LinePicture(design.LineOpts{
			Line: line(func(p credit.Point) money.Money { return p.Owed }), Name: kit.Msg("web.credit.course.owed"),
			Other: line(func(p credit.Point) money.Money { return p.Target }), OtherName: kit.Msg("web.credit.course.target"),
			Today: func(t *rx.Track) time.Time { return page(t).Today },
		}),
		Note: func(t *rx.Track) []design.Sentence {
			if n := page(t).History.LeftOut; n > 0 {
				return []design.Sentence{design.SayCount("web.credit.course.leftOut", n)}
			}
			return nil
		},
		Empty:   &widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: kit.Msg("web.credit.course.none"), Text: kit.Msg("web.credit.course.none.text")},
		IsEmpty: func(t *rx.Track) bool { return len(page(t).History.Points) < 2 },
	})
}

// changed is the message of the picture: how far what is owed has moved since its first day.
func changed(ctx context.Context, p credit.Page) string {
	if len(p.History.Points) < 2 {
		return i18n.T(ctx, "web.credit.course")
	}
	return i18n.T(ctx, whose(p, "web.credit.course."+string(p.History.Way)), design.Named("member", p.Member),
		i18n.Str("amount", design.AmountText(p.History.Change)), i18n.Str("day", design.DaySaid(p.History.Since, design.DayFull)))
}
