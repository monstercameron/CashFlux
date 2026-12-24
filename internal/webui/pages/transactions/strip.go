// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// strip is what to ask for to draw the days of the month above the list. It keeps the whole month
// while one of its days is chosen. Other spans and a search have no strip.
func (l look) strip() (view transactions.View, chosen time.Time, there bool) {
	view = l.view()
	if l.layout != listing || view.Search != "" {
		return view, time.Time{}, false
	}
	switch at := view.Time; at.Kind {
	case transactions.ThisMonth, transactions.Month:
		return view, time.Time{}, true
	case transactions.Days:
		if !at.From.IsZero() && at.From.Equal(at.To) {
			view.Time = transactions.Time{Kind: transactions.Month, From: at.From.AddDate(0, 0, 1-at.From.Day())}
			return view, at.From, true
		}
	}
	return view, time.Time{}, false
}

// stripOf draws what was spent on each day. A press on a day shows only that day, and a press on it
// again the whole month.
func (p *ledger) stripOf(ctx context.Context, s rx.Getter[sheet]) h.Node {
	chosen := func(t *rx.Track) time.Time { _, day, _ := s(t).look.strip(); return day }
	there := func(t *rx.Track) bool {
		_, _, there := s(t).look.strip()
		return there && len(s(t).calendar.Days) > 0
	}
	again := func(t *rx.Track) bool {
		day, at := chosen(t), p.pointed.Get(t)
		return !day.IsZero() && (at == "" || at == design.PartOfDay(day))
	}
	return h.If(there, func(ctx context.Context) h.Node {
		return design.Showpiece(ctx, design.ShowpieceOpts{
			ID: "days", Title: kit.Msg("web.transactions.strip"), Pointed: p.pointed, Slim: true,
			Picture: design.StripPicture(design.StripOpts{
				Month: func(t *rx.Track) time.Time { return s(t).calendar.Month }, Monday: s(rx.Untracked()).calendar.Monday,
				Days: func(t *rx.Track) []design.StripDay { return inked(ctx, s(t).calendar.Days) }, Today: p.today, Chosen: chosen,
			}),
			Choose: func(id string) {
				day := design.DayOfPart(id)
				if day.Equal(chosen(rx.Untracked())) {
					p.turnTo(day.Format(monthLayout))
					return
				}
				words := without(append([]string{pageKey}, timeKeys...)...)
				words[fromKey], words[toKey] = day.Format(time.DateOnly), day.Format(time.DateOnly)
				p.show(words)
			},
			ChooseLabel: kit.Fn(func(t *rx.Track) string {
				if again(t) {
					return i18n.T(ctx, "web.transactions.strip.all")
				}
				return i18n.T(ctx, "web.transactions.strip.day")
			}),
		})
	})
}

func inked(ctx context.Context, days []transactions.DaySum) []design.StripDay {
	out := make([]design.StripDay, len(days))
	for i, day := range days {
		note := []string{plural(ctx, "web.transactions.strip.count", day.Count)}
		if day.In.Amount.IsPositive() {
			note = append(note, i18n.T(ctx, "web.transactions.strip.in", i18n.Str("amount", design.AmountText(day.In.Amount))))
		}
		out[i] = design.StripDay{Day: day.Day, Amount: day.Spent.Amount}
		if !day.Spent.Complete() {
			missing := i18n.Str("currencies", strings.Join(day.Spent.Missing, ", "))
			if day.Spent.Amount.IsZero() {
				out[i].Open = i18n.T(ctx, "web.transactions.strip.noRate", missing)
			} else {
				note = append(note, i18n.T(ctx, "web.transactions.strip.without", missing))
			}
		}
		out[i].Note = strings.Join(note, ", ")
	}
	return out
}
