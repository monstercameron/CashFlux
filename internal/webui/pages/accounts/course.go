// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// course is how the balance came about and where it goes.
func (p *page) course(ctx context.Context, debt bool, now rx.Getter[accounts.Details]) h.Node {
	chosen := rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) {
		word := allMonths
		if months := monthsAt(p.rc)(t); months > 0 {
			word = strconv.Itoa(months)
		}
		chosen.Set(word)
	})
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return design.Segmented(ctx, kit.SegmentedOpts{
				Common: kit.Common{ID: "months"}, Label: kit.Msg("web.accounts.months"), Value: chosen,
				Options:  design.WordOptions("web.accounts.months.", strconv.Itoa(halfYear), strconv.Itoa(year), allMonths),
				OnChange: func(months string) { design.SetWord(p.rc, monthsKey, months) },
			})
		},
		func(ctx context.Context) h.Node {
			opts := design.TrendOpts{
				Title:    kit.Fn(func(t *rx.Track) string { return p.message(ctx, now(t)) }),
				Past:     func(t *rx.Track) []design.DayAmount { return design.DayAmounts(now(t).Past) },
				Expected: func(t *rx.Track) []design.DayAmount { return design.DayAmounts(now(t).Ahead) },
			}
			if debt {
				opts.Ink = design.OwedInk
				opts.Say = func(amount money.Money, full bool) string { return debtListedBalance(ctx, amount, full) }
			}
			return design.Trend(ctx, opts)
		},
		func(ctx context.Context) h.Node {
			return quiet(func(t *rx.Track) string {
				d := now(t)
				says := flow(ctx, d)
				if next := d.Ahead; len(next) > 0 {
					says += " " + i18n.T(ctx, "web.accounts.chart.dotted", i18n.Str("day", design.Day(ctx, next[len(next)-1].Day, p.today())))
				}
				if len(d.AheadMissing) > 0 {
					says += " " + i18n.T(ctx, "web.accounts.chart.noRate", i18n.Str("currencies", design.Listed(ctx, d.AheadMissing)))
				}
				return says
			})
		},
	}})
}

// message is what the line shows: the day to look out for, or else how far back it goes.
func (p *page) message(ctx context.Context, d accounts.Details) string {
	switch {
	case d.Low != nil && d.Low.Cause != "":
		return i18n.T(ctx, "web.accounts.chart.low", i18n.Str("amount", design.AmountText(d.Low.Amount)),
			i18n.Str("when", design.OnDay(ctx, d.Low.Day, p.today())), design.Named("cause", d.Low.Cause))
	case d.Low != nil:
		return i18n.T(ctx, "web.accounts.chart.lowest", i18n.Str("amount", design.AmountText(d.Low.Amount)), i18n.Str("when", design.OnDay(ctx, d.Low.Day, p.today())))
	case len(d.Past) > 0:
		key := "web.accounts.chart.past"
		if d.Valued {
			key = "web.accounts.chart.pastValue"
		}
		return i18n.T(ctx, key, i18n.Str("day", design.Day(ctx, d.Past[0].Day, p.today())))
	}
	return ""
}

// flow is what happened this month: money in and out, or for things with a value their change. What those figures
// leave out is named, so that nobody reads that nothing came in when a transfer did.
func flow(ctx context.Context, d accounts.Details) string {
	if d.Change == nil {
		if overall := overallValuationSays(ctx, d); overall != "" {
			return overall
		}
		return strings.Join(flowSays(ctx, d), " ")
	}
	gain := d.Gain()
	monthSays := i18n.T(ctx, "web.accounts.change."+string(gain.Kind), i18n.Str("amount", design.AmountText(gain.Amount)))
	if overall := overallValuationSays(ctx, d); overall != "" {
		return monthSays + " " + overall
	}
	return monthSays
}

func flowSays(ctx context.Context, d accounts.Details) []string {
	quiet, moved := d.Flow() == accounts.NoWay, d.Transfers() != accounts.NoWay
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
	switch d.Transfers() {
	case accounts.BothWays:
		out = append(out, i18n.T(ctx, "web.accounts.flow.moved", brought, took))
	case accounts.InOnly:
		out = append(out, i18n.T(ctx, "web.accounts.flow.brought", brought))
	case accounts.OutOnly:
		out = append(out, i18n.T(ctx, "web.accounts.flow.took", took))
	}
	if by := d.Correction(); by.Kind != accounts.NoShift {
		out = append(out, i18n.T(ctx, "web.accounts.flow.corrected."+string(by.Kind), i18n.Str("amount", design.AmountText(by.Amount))))
	}
	if d.LeftOut > 0 {
		out = append(out, i18n.Plural(ctx, "web.accounts.flow.left", float64(d.LeftOut), design.Count("count", d.LeftOut)))
	}
	return out
}
