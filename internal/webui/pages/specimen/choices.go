// SPDX-License-Identifier: MIT

package specimen

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/charts"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// choicesPart has what looks the same on every page: choices with one, two and three lines on a phone,
// what opens and closes, and the legend of a chart.
func choicesPart(ctx context.Context, _ *router.Context) h.Node {
	return onPage(ctx, func(ctx context.Context) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
			choice("View", false, "Coming up", "All"),
			choice("Time", false, "1 month", "6 months", "1 year", "2 years", "5 years", "All"),
			choice("Page", true, "Cash", "Purchase", "Year ahead", "Retirement", "Paying back a debt", "Everything together", "Another household", "Nothing"),
			choice("Long words", false, "Krankenversicherungsbeitrag", "Haftpflichtversicherungsbeitragsrechnung", "Rent"),
			func(ctx context.Context) h.Node {
				return kit.Disclosure(ctx, kit.DisclosureOpts{Common: kit.Common{ID: "quiet"}, Summary: kit.Lit("Show the numbers"), Quiet: true, Body: words("The numbers.")})
			},
			func(ctx context.Context) h.Node {
				return design.Panel(ctx, widgets.PanelOpts{Common: kit.Common{ID: "sum"}, Title: kit.Lit("How this adds up"), HeadingLevel: 2, Collapsible: true, Open: rx.New(false), Body: words("What it adds up from.")})
			},
			func(ctx context.Context) h.Node {
				// Twelve months, so that large letters have to leave some of the names out.
				var months []kit.Text
				in, out := charts.Values{Key: "in", Name: kit.Lit("Came in"), Slot: 1}, charts.Values{Key: "out", Name: kit.Lit("Spent"), Slot: 8}
				for month := range 12 {
					months = append(months, kit.Lit(time.Month(month + 1).String()[:3]))
					in.Values, out.Values = append(in.Values, float64(4200+month%5*50)), append(out.Values, float64(3100+month%4*500))
				}
				return charts.Bar(ctx, charts.BarOpts{Common: kit.Common{ID: "flow"}, Title: kit.Lit("Money in and out"), Labels: rx.Const(months), Series: rx.Const([]charts.Values{in, out}),
					FormatValue: func(value float64) string { return "$" + strconv.Itoa(int(value)) }})
			},
		}})
	})
}

func choice(label string, wrap bool, texts ...string) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node {
		options := make([]kit.Option, len(texts))
		for i, text := range texts {
			options[i] = kit.Option{Value: text, Label: kit.Lit(text)}
		}
		id := strings.ToLower(strings.ReplaceAll(label, " ", "-"))
		return design.Segmented(ctx, kit.SegmentedOpts{Common: kit.Common{ID: id, Size: kit.SizeSm}, Label: kit.Lit(label), Value: rx.New(texts[0]), Options: options, Wrap: wrap})
	}
}

func words(text string) func(context.Context) h.Node {
	return func(context.Context) h.Node { return h.P(h.T(text)) }
}
