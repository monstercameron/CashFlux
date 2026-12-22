// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/charts"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// DayAmount is an amount on a day.
type DayAmount struct {
	Day    time.Time
	Amount money.Money
}

// TrendOpts parameterises Trend. All amounts are in one currency, and each list is in the order
// of its days.
type TrendOpts struct {
	// Title says what the line shows: "Up $640 since January".
	Title kit.Text
	// Name and OtherName name the two lines, when there are two.
	Name, OtherName kit.Text
	Past            rx.Getter[[]DayAmount]
	// Expected goes on where Past ends, drawn lighter. Nil leaves it out.
	Expected rx.Getter[[]DayAmount]
	// Other is a second line to compare with. Nil leaves it out.
	Other rx.Getter[[]DayAmount]
}

// trendLine is one line of a Trend, with the look that sets it apart without its colour.
type trendLine struct {
	key    string
	name   kit.Text
	points rx.Getter[[]DayAmount]
	style  charts.LineStyle
}

// Trend draws an amount over time. The scale follows the amounts, with a line at zero when they
// cross it. "Show data" opens a table with the same numbers. Until there are two days to compare
// it says so.
func Trend(ctx context.Context, o TrendOpts) h.Node {
	lines := o.lines()
	return h.Key(func(t *rx.Track) string { return linesOf(t, lines) }, func(ctx context.Context, shape string) h.Node {
		drawn, crosses := strings.CutSuffix(shape, " crosses")
		var shown []trendLine
		var styles []charts.LineStyle
		for _, line := range lines {
			if strings.Contains(drawn, line.key) {
				shown, styles = append(shown, line), append(styles, line.style)
			}
		}
		if len(shown) == 0 {
			return h.P(noteStyle.Sheet(), kit.Msg("web.trend.tooFew").Node(ctx))
		}
		series := func(t *rx.Track) []charts.Series { return seriesOf(t, shown) }
		o := charts.LineOpts{
			Title: o.Title, Series: series, Styles: styles, XScale: charts.XTime, DataToggle: true,
			FormatX: func(x float64) string { return writeDate(x, series(rx.Untracked())) },
			FormatY: func(y float64) string {
				code := shown[0].points(rx.Untracked())[0].Amount.Currency
				return AmountText(money.New(currency.MinorFromMajor(y, code), code))
			},
		}
		if crosses {
			o.Annotations = []charts.Annotation{{Axis: charts.AxisY, Label: kit.Msg("web.trend.zero")}}
		}
		return charts.Line(ctx, o)
	})
}

func (o TrendOpts) lines() []trendLine {
	name := firstOf(o.Name, kit.Msg("web.trend.past"))
	lines := []trendLine{{key: "past", name: name, points: o.Past, style: charts.LineStyle{Palette: 1, Weight: charts.StrokeStrong, Dash: charts.LineDashSolid}}}
	if o.Expected != nil {
		lines = append(lines, trendLine{key: "expected", name: kit.Msg("web.trend.expected"), style: charts.LineStyle{Palette: 1, Weight: charts.StrokeThin, Dash: charts.LineDashShort},
			points: func(t *rx.Track) []DayAmount { return goingOn(o.Past(t), o.Expected(t)) }})
	}
	if o.Other != nil {
		lines = append(lines, trendLine{key: "other", name: o.OtherName, points: o.Other, style: charts.LineStyle{Palette: 2, Dash: charts.LineDashLong}})
	}
	return lines
}

// goingOn starts what is expected at the last known point, so that the line has no hole.
func goingOn(past, expected []DayAmount) []DayAmount {
	if len(past) == 0 || len(expected) == 0 {
		return expected
	}
	return append([]DayAmount{past[len(past)-1]}, expected...)
}

// linesOf says which lines there are to draw and whether they cross zero. The chart takes these
// only when it is built.
func linesOf(t *rx.Track, lines []trendLine) string {
	var shape strings.Builder
	above, below, days := false, false, 0
	for _, line := range lines {
		points := line.points(t)
		if len(points) == 0 {
			continue
		}
		shape.WriteString(line.key + " ")
		days = max(days, len(points))
		for _, p := range points {
			above, below = above || p.Amount.Amount > 0, below || p.Amount.Amount < 0
		}
	}
	if days < 2 {
		return ""
	}
	if above && below {
		return shape.String() + " crosses"
	}
	return shape.String()
}

func seriesOf(t *rx.Track, lines []trendLine) []charts.Series {
	out := make([]charts.Series, len(lines))
	for i, line := range lines {
		out[i] = charts.Series{Key: line.key, Name: line.name}
		for _, p := range line.points(t) {
			out[i].Points = append(out[i].Points, charts.Point{X: float64(p.Day.Unix()), Y: PlotValue(p.Amount)})
		}
	}
	return out
}

// writeDate leaves the year out while all days are in one.
//
// Stands in for monstercameron/GoWebFrameWidgets#209.
func writeDate(seconds float64, series []charts.Series) string {
	day := time.Unix(int64(seconds), 0).UTC()
	for _, s := range series {
		for _, p := range s.Points {
			if time.Unix(int64(p.X), 0).UTC().Year() != day.Year() {
				return day.Format("Jan 2, 2006")
			}
		}
	}
	return day.Format("Jan 2")
}
