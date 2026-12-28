// SPDX-License-Identifier: MIT

package debt

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// colours is how many bands can have one of their own.
const colours = 8

// bands lays the debt that is gone last at the bottom, so that the others melt away from above.
// Each keeps its colour whatever is tried. A dotted line shows how it goes without the extra.
func (p *plan) bands(ctx context.Context, now rx.Getter[debt.Plan], shown rx.Getter[debt.Stop]) design.Picture {
	return design.BandsPicture(design.BandsOpts{
		Today: func(t *rx.Track) time.Time { page, _ := p.data.Get(t); return page.Today }, LineName: kit.Msg("web.debt.road.all"), Line: func(t *rx.Track) []design.DayAmount { return whole(shown(t).Road) },
		OtherName: kit.Msg("web.debt.road.without"),
		Other: func(t *rx.Track) []design.DayAmount {
			if stops := now(t).Stops; len(stops) > 0 && !shown(t).Extra.IsZero() {
				return whole(stops[0].Road)
			}
			return nil
		},
		Bands: func(t *rx.Track) []design.TimeBand {
			frame, _ := p.frame.Get(t)
			inks := map[string]design.Ink{}
			for i, planned := range frame.Planned {
				inks[planned.AccountID] = design.Ink(i%colours + 1)
			}
			debts := shown(t).Road.Debts
			out := make([]design.TimeBand, len(debts))
			for i, d := range debts {
				gone := ""
				if !d.Done.IsZero() {
					gone = design.Month(d.Done)
				}
				out[len(out)-1-i] = design.TimeBand{ID: d.AccountID, Name: d.Name, Note: gone, Amounts: d.Left, Ink: inks[d.AccountID]}
			}
			return out
		},
		Marks: func(t *rx.Track) []design.LineMark { return ends(ctx, shown(t)) },
	})
}

// whole is what is left of all debts together.
func whole(road debt.Road) []design.DayAmount {
	out := make([]design.DayAmount, len(road.Left))
	for i, left := range road.Left {
		out[i] = design.DayAmount{Day: road.Days[i], Amount: left}
	}
	return out
}

// ends marks the days on which debts are gone. The last one comes first and then the others in turn,
// because only the end and the first debt that is gone always have words.
func ends(ctx context.Context, stop debt.Stop) []design.LineMark {
	var out []design.LineMark
	gone := map[int]int{}
	for i, d := range stop.Road.Debts {
		at := slices.IndexFunc(d.Left, money.Money.IsZero)
		if d.Done.IsZero() || at < 0 {
			continue
		}
		mark := design.LineMark{Day: stop.Road.Days[at], Text: i18n.T(ctx, "web.debt.road.gone", i18n.Str("debt", d.Name)), Tone: design.Good}
		if gone[at]++; gone[at] > 1 {
			mark.Text, out = i18n.Plural(ctx, "web.debt.road.several", float64(gone[at]), design.Count("count", gone[at])), out[:len(out)-1]
		}
		if i == len(stop.Road.Debts)-1 {
			mark.Text = i18n.T(ctx, "web.debt.row.done", i18n.Str("month", design.Month(stop.Done)))
		}
		out = append(out, mark)
	}
	if last := len(out) - 1; last > 0 {
		out = append([]design.LineMark{out[last]}, out[:last]...)
	}
	return out
}
