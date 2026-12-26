// SPDX-License-Identifier: MIT

package health

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

var ratingTones = map[health.Rating]design.Tone{health.OnTarget: design.Good, health.Short: design.Watch, health.NoPoints: design.Bad}

// factors lists what the score is made of, most costly first, and what is not in it. A row and its part
// of the dial light each other up through pointed.
func factors(ctx context.Context, page rx.Getter[health.Page], pointed *rx.Signal[string]) h.Node {
	list := func(title string, rows func(context.Context, health.Page) []design.Row) func(context.Context) h.Node {
		get := func(t *rx.Track) []design.Row { return rows(ctx, page(t)) }
		return func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return len(get(t)) > 0 }, func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Label: kit.Msg(title), Title: kit.Msg(title), Rows: get, Pointed: pointed})
			})
		}
	}
	return design.Stacked(ctx, list("web.health.counts", counted), list("web.health.left", notCounted))
}

// counted are the factors with their points, which add up to the score.
func counted(ctx context.Context, p health.Page) []design.Row {
	var rows []design.Row
	for _, f := range p.Factors {
		part := parts[f.Kind]
		row := design.Row{ID: string(f.Kind), Part: string(f.Kind), Title: i18n.T(ctx, titleKey(f.Kind)), Href: openAddress(string(f.Kind)), Facts: []design.Fact{{Text: part.is(ctx, p)}}}
		if p.Score != nil {
			row.Meter = &design.Meter{Percent: f.Level, Tone: ratingTones[f.Rating]}
			if !noDebts(p, f.Kind) {
				row.Meter.Marker, row.Meter.MarkerText = f.GoodLevel, i18n.T(ctx, "web.health."+string(f.Kind)+".good")
				row.Facts = append(row.Facts, design.Fact{Text: row.Meter.MarkerText})
			}
			row.Reading = i18n.T(ctx, "web.health.points", i18n.Int("points", f.Points), i18n.Int("of", f.Of))
		}
		rows = append(rows, row)
	}
	if p.Score != nil && p.Score.Deducted > 0 {
		rows = append(rows, design.Row{
			ID: "over", Part: "over", Title: i18n.T(ctx, "web.health.over"), Detail: i18n.T(ctx, "web.health.over.says"),
			Reading: i18n.T(ctx, "web.health.over.points", i18n.Int("points", p.Score.Deducted)), Tone: design.Bad,
		})
	}
	return rows
}

// noDebts reports a row that needs no target: without debts there is nothing to keep below it.
func noDebts(p health.Page, kind health.FactorKind) bool {
	return kind == health.PaymentsFactor && have(p.Payments).Case == health.NoDebts
}

func notCounted(ctx context.Context, p health.Page) []design.Row {
	rows := make([]design.Row, len(p.NotCounted))
	for i, n := range p.NotCounted {
		title := i18n.T(ctx, titleKey(n.Kind))
		rows[i] = design.Row{ID: string(n.Kind), Title: title,
			Detail: design.Say("web.health.left."+string(n.Reason), design.Word("day", design.Day(ctx, n.Day, p.Today)), currencies(ctx, n.Missing)).String(ctx)}
		if p.CanEdit {
			rows[i].Actions = completing(n)
			if n.Reason == health.NoRate && len(rows[i].Actions) > 0 {
				rows[i].ActionLabels = []kit.Text{kit.Msg("web.health.add.rate.for", i18n.Str("part", title))}
			}
		}
	}
	return rows
}

// completing is the button that brings in what is missing, when there is one place to do that.
func completing(n health.NotCounted) []widgets.Action {
	add := func(id, address string) []widgets.Action {
		return []widgets.Action{{ID: id, Label: kit.Msg("web.health.add." + id), Variant: kit.Ghost, Href: address}}
	}
	switch {
	case n.Reason == health.NoBudgets:
		return add("budget", at("/budgets", design.OpenKey, design.OpenNew))
	case n.Reason == health.NoRate:
		return add("rate", currencyRates)
	case n.Reason == health.NoLimits && n.AccountID != "":
		return add("limit", at("/accounts", "edit", n.AccountID))
	}
	return nil
}

func titleKey(kind health.FactorKind) string { return "web.health." + string(kind) }
