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

// history draws what is owned above zero and what is owed below it, with net worth as the line
// between them. A stretch chosen on it is what the parts below are about.
func (w *worth) history(ctx context.Context, page rx.Getter[networth.Page]) h.Node {
	// The picture has no language of its own, so the names come to it translated.
	said := func(key string) kit.Text { return kit.Fn(func(*rx.Track) string { return i18n.T(ctx, key) }) }
	return design.Showpiece(ctx, design.ShowpieceOpts{
		ID: "history",
		Title: kit.Fn(func(t *rx.Track) string {
			p := page(t)
			return i18n.T(ctx, titles[direction{p.Answer.Way, p.Answer.Below}], i18n.Str("day", opened(ctx, p)))
		}),
		Picture: design.SidesPicture(design.SidesOpts{
			Points: func(t *rx.Track) []design.SidesPoint {
				points := page(t).Points
				out := make([]design.SidesPoint, len(points))
				for i, point := range points {
					out[i] = design.SidesPoint{Day: point.Day, Up: point.Own, Down: point.Owe, Line: point.Net}
				}
				return out
			},
			UpName: said("web.networth.own"), DownName: said("web.networth.owe"), LineName: said("web.networth.title"),
			Marks: func(t *rx.Track) []design.LineMark { return marks(ctx, page(t).Marks) },
			Today: page(rx.Untracked()).Today,
			Stretch: &design.Stretch{
				From:   func(t *rx.Track) time.Time { return w.stretch(t).From },
				To:     func(t *rx.Track) time.Time { return w.stretch(t).To },
				Choose: w.chooseDays,
			},
		}),
		Note: func(t *rx.Track) []design.Sentence { return ahead(page(t).Next) },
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

// ahead says when the next round figure would be reached.
func ahead(next *networth.Next) []design.Sentence {
	if next == nil {
		return nil
	}
	return []design.Sentence{design.SayCount("web.networth.next", next.Months, design.Word("amount", whole(next.Amount)))}
}
