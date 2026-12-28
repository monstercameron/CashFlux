// SPDX-License-Identifier: MIT

package networth

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// titles are the messages of the picture, seen from above zero or from below.
var titles = map[direction]string{
	{networth.Up, false}:      "web.networth.chart.up",
	{networth.Down, false}:    "web.networth.chart.down",
	{networth.Same, false}:    "web.networth.chart.same",
	{networth.Started, false}: "web.networth.chart.started",
	{networth.Up, true}:       "web.networth.chart.below.up",
	{networth.Down, true}:     "web.networth.chart.below.down",
	{networth.Same, true}:     "web.networth.chart.below.same",
	{networth.Started, true}:  "web.networth.chart.started",
}

// history draws net worth on an axis that fits it, so that a change of a few percent can be seen. The
// other view lays what is owned above zero and what is owed below it under the same line. A stretch
// chosen on it is what the parts below are about.
func (w *worth) history(ctx context.Context, page rx.Getter[networth.Page]) h.Node {
	band := func(id string, ink design.Ink, amount func(networth.Point) money.Money) rx.Getter[[]design.TimeBand] {
		return func(t *rx.Track) []design.TimeBand {
			if !w.showsSides(t) {
				return nil
			}
			out := design.TimeBand{ID: id, Name: i18n.T(ctx, "web.networth."+id), Ink: ink}
			for _, point := range page(t).Points {
				out.Amounts = append(out.Amounts, amount(point))
			}
			return []design.TimeBand{out}
		}
	}
	return design.Showpiece(ctx, design.ShowpieceOpts{
		ID: "history",
		Title: kit.Fn(func(t *rx.Track) string {
			p := page(t)
			return i18n.T(ctx, titles[direction{p.Answer.Way, p.Answer.Below}], i18n.Str("day", opened(p)))
		}),
		Control: w.sidesOrNot,
		Picture: design.BandsPicture(design.BandsOpts{
			Line: func(t *rx.Track) []design.DayAmount {
				points := page(t).Points
				out := make([]design.DayAmount, len(points))
				for i, point := range points {
					out[i] = design.DayAmount{Day: point.Day, Amount: point.Net}
				}
				return out
			},
			LineName: kit.Msg("web.networth.title"),
			Bands:    band("own", design.OwnedInk, func(p networth.Point) money.Money { return p.Own }),
			Below:    band("owe", design.OwedInk, func(p networth.Point) money.Money { return p.Owe }),
			Marks:    func(t *rx.Track) []design.LineMark { return marks(ctx, page(t).Marks) },
			Today:    func(t *rx.Track) time.Time { return page(t).Today },
			Stretch: &design.Stretch{
				From:   func(t *rx.Track) time.Time { return w.stretch(t).From },
				To:     func(t *rx.Track) time.Time { return w.stretch(t).To },
				Choose: w.chooseDays,
			},
		}),
	})
}

// marks says in a few words what moved net worth so far at once.
func marks(ctx context.Context, found []networth.Mark) []design.LineMark {
	out := make([]design.LineMark, len(found))
	for i, mark := range found {
		out[i] = design.LineMark{Day: mark.Day, Text: i18n.T(ctx, "web.networth.mark."+string(mark.Reason.Kind)+"."+string(mark.Way), i18n.Str("amount", whole(mark.Reason.Amount)))}
		if mark.Way == networth.Up {
			out[i].Tone = design.Good
		}
	}
	return out
}
