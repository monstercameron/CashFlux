// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// partDay is how a picture names a day.
const partDay = "20060102"

// openDay opens a day of the picture.
func (p *page) openDay(id string) {
	if day, err := time.Parse(partDay, id); err == nil {
		p.open(panel{openVerb, dayID}, dueKey, day.Format(time.DateOnly))
	}
}

// fallsOn is everything that is due on a day of the picture, also what is charged to a card.
func (s sheet) fallsOn(id string) []recurring.Due {
	all := slices.Concat(s.Forecast.Events, s.Forecast.OutsideCash)
	return slices.DeleteFunc(all, func(due recurring.Due) bool { return s.paidOn(due).Format(partDay) != id })
}

// day is one day of the picture: what is due, what can be done about it, and what is left then.
func (p *page) day(ctx context.Context) h.Node {
	day, err := time.Parse(time.DateOnly, p.rc.PeekQuery(dueKey))
	if err != nil {
		return design.Gone(ctx, p.close)
	}
	rows := func(t *rx.Track) []design.Row {
		s := p.now(t)
		var out []design.Row
		for _, due := range s.fallsOn(day.Format(partDay)) {
			// The button is what the day was opened for, and what is left stands above.
			due.Ask, due.Left = true, nil
			out = append(out, p.due(ctx, s, due))
		}
		return out
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return says(ctx, func(t *rx.Track) []design.Sentence {
				s := p.now(t)
				for _, balance := range s.Forecast.KnownDays() {
					if balance.Day.Equal(day) {
						tone := design.Plain
						if balance.Amount.IsNegative() {
							tone = design.Bad
						}
						return []design.Sentence{design.Say("web.recurring.day.left", design.Figure("amount", design.AmountText(balance.Amount), tone))}
					}
				}
				return nil
			})
		},
		func(ctx context.Context) h.Node {
			return h.IfElse(func(t *rx.Track) bool { return len(rows(t)) == 0 }, func(ctx context.Context) h.Node {
				return design.EmptyState(ctx, widgets.EmptyOpts{Title: kit.Msg("web.recurring.day.none"), HeadingLevel: 3, Compact: true})
			}, func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.recurring.day.due"), Rows: rows})
			})
		},
	}})
}

// dayTitle names the day of the drawer: "Monday, March 23".
func (p *page) dayTitle(ctx context.Context) string {
	day, err := time.Parse(time.DateOnly, p.rc.PeekQuery(dueKey))
	if err != nil {
		return i18n.T(ctx, "web.recurring.title")
	}
	return design.DateText(day, design.DayAndWeek)
}
