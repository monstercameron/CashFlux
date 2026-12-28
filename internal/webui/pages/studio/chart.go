// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"math"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/charts"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// chart draws what a tile shows over time or in shares. Whoever can open the tile can also have the
// months as a table. A low one is for a small picture of the tile.
func chart(ctx context.Context, shown studio.Shown, table, low bool) h.Node {
	if len(shown.Slices) > 0 {
		return shareBar(ctx, shown)
	}
	if past := course(shown); past != nil {
		return design.Trend(ctx, design.TrendOpts{Title: kit.Lit(message(ctx, shown).String(ctx)), Past: rx.Const(past), Small: low})
	}
	return monthBars(ctx, shown, table, low)
}

// course is net worth from month to month, for a line. It is nil for what is drawn as bars: a sum of
// each month, a figure that is no amount, and anything with a month that could not be worked out.
func course(shown studio.Shown) []design.DayAmount {
	if !shown.Link.Worth || shown.Says.Kind == "" || len(shown.Points) < 2 {
		return nil
	}
	out := make([]design.DayAmount, len(shown.Points))
	for i, point := range shown.Points {
		if point.Value == nil || point.Value.Kind != studio.Amount {
			return nil
		}
		out[i] = design.DayAmount{Day: point.Day, Amount: point.Value.Money}
	}
	return out
}

func shareBar(ctx context.Context, shown studio.Shown) h.Node {
	parts := make([]charts.Share, len(shown.Slices))
	for i, slice := range shown.Slices {
		name := design.BudgetName(ctx, slice.ID, slice.Name)
		if slice.Rest {
			name = i18n.T(ctx, "web.studio.chart.rest")
		}
		parts[i] = charts.Share{ID: "slice " + slice.ID, Label: kit.Lit(name), Value: plotHundredths(int64(slice.Hundredths)), Text: kit.Lit(valueText(ctx, slice.Value))}
	}
	return charts.ShareBar(ctx, charts.ShareBarOpts{Common: kit.Common{AriaLabel: kit.Lit(shownTitle(ctx, shown.Title))}, Shares: rx.Const(parts)})
}

// monthBars has a bar for each month, or two for what came in and what was spent.
func monthBars(ctx context.Context, shown studio.Shown, table, low bool) h.Node {
	title := shownTitle(ctx, shown.Title)
	var labels []kit.Text
	first := charts.Values{Key: "first", Name: kit.Lit(title), Slot: 8}
	second := charts.Values{Key: "second", Name: kit.Msg("web.studio.chart.out"), Slot: 8}
	paired := false
	for _, point := range shown.Points {
		labels = append(labels, kit.Lit(design.DateText(point.Day, design.MonthShort)))
		first.Values = append(first.Values, plot(point.Value))
		second.Values = append(second.Values, plot(point.Second))
		paired = paired || point.Second != nil
	}
	series := []charts.Values{first}
	if paired {
		// Money in is green and money out in ink, as everywhere.
		first.Name, first.Slot = kit.Msg("web.studio.chart.in"), 1
		series = []charts.Values{first, second}
	}
	// What does not fit in a small picture is cut off at its end, so the names of the colours come first.
	size, legend := kit.SizeMd, charts.LegendAuto
	if low {
		size = kit.SizeSm
		if paired {
			legend = charts.LegendTop
		}
	}
	return design.BarRoom(ctx, low, charts.Bar(ctx, charts.BarOpts{
		Common: kit.Common{AriaLabel: kit.Lit(title), Size: size}, Legend: legend, DataToggle: table, Labels: rx.Const(labels), Series: rx.Const(series),
		FormatValue: func(value float64) string { return plottedText(ctx, shown.Points, value) },
	}))
}

// plot is the height of a bar. A month that could not be worked out has none.
func plot(value *studio.Value) float64 {
	switch {
	case value == nil:
		return math.NaN()
	case value.Kind == studio.Amount:
		return currency.MajorFromMinor(value.Money.Amount, value.Money.Currency)
	}
	return plotHundredths(value.Hundredths)
}

// roomier goes before a label. The axis has room for as many average characters as a label has, and "%"
// and the digits of a short amount are wider than those. The word joiner takes no room itself
// (monstercameron/GoWebFrameWidgets#277, mended from v0.21.0 on).
const roomier = "\u2060"

// plottedText writes a number on the scale of a chart the way the figure itself is written.
func plottedText(ctx context.Context, points []studio.Point, value float64) string {
	for _, point := range points {
		if point.Value == nil {
			continue
		}
		switch point.Value.Kind {
		case studio.Amount:
			code := point.Value.Money.Currency
			return roomier + design.AmountText(money.New(currency.MinorFromMajor(value, code), code))
		case studio.Percent:
			return roomier + i18n.T(ctx, "web.studio.percent", i18n.Str("number", decimalText(ctx, value)))
		}
		return decimalText(ctx, value)
	}
	return ""
}
