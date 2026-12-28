// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// course is how the balance came about and where it goes.
func (p *page) course(ctx context.Context, now rx.Getter[accounts.Details]) h.Node {
	chosen := rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) {
		word := allDays
		if days := daysAt(p.rc)(t); days > 0 {
			word = strconv.Itoa(days)
		}
		chosen.Set(word)
	})
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return design.Segmented(ctx, kit.SegmentedOpts{
				Common: kit.Common{ID: "days"}, Label: kit.Msg("web.accounts.days"), Value: chosen,
				Options: options("web.accounts.days.", strconv.Itoa(quarter), strconv.Itoa(year), allDays), OnChange: func(days string) { p.put(daysKey, days) },
			})
		},
		func(ctx context.Context) h.Node {
			return design.Trend(ctx, design.TrendOpts{
				Title:    kit.Fn(func(t *rx.Track) string { return p.message(ctx, now(t)) }),
				Past:     func(t *rx.Track) []design.DayAmount { return amounts(now(t).Past) },
				Expected: func(t *rx.Track) []design.DayAmount { return amounts(ahead(now(t))) },
			})
		},
		func(ctx context.Context) h.Node {
			return quiet(func(t *rx.Track) string { return flow(ctx, now(t)) })
		},
	}})
}

// ahead leaves out today, with which the past ends.
func ahead(d accounts.Details) []accounts.DayBalance {
	if len(d.Ahead) == 0 || len(d.Past) == 0 || d.Ahead[0].Day.After(d.Past[len(d.Past)-1].Day) {
		return d.Ahead
	}
	return d.Ahead[1:]
}

func amounts(days []accounts.DayBalance) []design.DayAmount {
	out := make([]design.DayAmount, len(days))
	for i, day := range days {
		out[i] = design.DayAmount(day)
	}
	return out
}

// message is what the line shows: the day to look out for, or else how far back it goes.
func (p *page) message(ctx context.Context, d accounts.Details) string {
	switch {
	case d.Low != nil && d.Low.Cause != "":
		return i18n.T(ctx, "web.accounts.chart.low", i18n.Str("amount", design.AmountText(d.Low.Amount)),
			i18n.Str("when", on(ctx, d.Low.Day, p.today())), i18n.Str("cause", d.Low.Cause))
	case d.Low != nil:
		return i18n.T(ctx, "web.accounts.chart.lowest", i18n.Str("amount", design.AmountText(d.Low.Amount)), i18n.Str("when", on(ctx, d.Low.Day, p.today())))
	case len(d.Past) > 0:
		return i18n.T(ctx, "web.accounts.chart.past", i18n.Str("day", design.Day(ctx, d.Past[0].Day, p.today())))
	}
	return ""
}

// on writes a day as a part of a sentence: "on Friday", but "today".
func on(ctx context.Context, day, today time.Time) string {
	text := design.Day(ctx, day, today)
	for _, word := range []string{"yesterday", "today", "tomorrow"} {
		if text == i18n.T(ctx, "web.day."+word) {
			return text
		}
	}
	return i18n.T(ctx, "web.accounts.on", i18n.Str("day", text))
}

// flow is what happened this month: money in and out, or for things with a value their change. What those figures
// leave out is named, so that nobody reads that nothing came in when a transfer did.
func flow(ctx context.Context, d accounts.Details) string {
	switch {
	case d.Change == nil:
		return strings.Join(flowSays(ctx, d), " ")
	case d.Change.IsPositive():
		return i18n.T(ctx, "web.accounts.change.up", i18n.Str("amount", design.AmountText(*d.Change)))
	case d.Change.IsNegative():
		return i18n.T(ctx, "web.accounts.change.down", i18n.Str("amount", design.AmountText(negOf(*d.Change))))
	}
	return i18n.T(ctx, "web.accounts.change.none")
}

func flowSays(ctx context.Context, d accounts.Details) []string {
	quiet, moved := d.In.IsZero() && d.Out.IsZero(), !d.Brought.IsZero() || !d.Took.IsZero()
	brought, took := i18n.Str("in", design.AmountText(d.Brought)), i18n.Str("out", design.AmountText(d.Took))
	var out []string
	switch in, went := i18n.Str("in", design.AmountText(d.In)), i18n.Str("out", design.AmountText(d.Out)); {
	case !quiet && moved:
		out = append(out, i18n.T(ctx, "web.accounts.flow.besides", in, went))
	case !quiet:
		out = append(out, i18n.T(ctx, "web.accounts.flow", in, went))
	case !moved && d.LeftOut == 0:
		out = append(out, i18n.T(ctx, "web.accounts.flow.none"))
	}
	switch {
	case !d.Brought.IsZero() && !d.Took.IsZero():
		out = append(out, i18n.T(ctx, "web.accounts.flow.moved", brought, took))
	case !d.Brought.IsZero():
		out = append(out, i18n.T(ctx, "web.accounts.flow.brought", brought))
	case !d.Took.IsZero():
		out = append(out, i18n.T(ctx, "web.accounts.flow.took", took))
	}
	if d.LeftOut > 0 {
		out = append(out, i18n.Plural(ctx, "web.accounts.flow.left", float64(d.LeftOut), design.Count("count", d.LeftOut)))
	}
	return out
}
