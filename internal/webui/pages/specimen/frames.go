// SPDX-License-Identifier: MIT

package specimen

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func frameParts() []part {
	return []part{
		{"values", "How values are written", values},
		{"beside", "Two columns, and an answer in the page", beside},
		{"steps", "One step at a time", steps},
	}
}

func values(ctx context.Context, _ *router.Context) h.Node {
	now := time.Date(2026, time.December, 21, 14, 24, 0, 0, time.UTC)
	mortgage, _ := money.NewRate(6875, 100_000)
	francs, _ := money.NewRate(100, 93)
	list := []struct{ part, text string }{
		{"RateText", design.RateText(mortgage)}, {"ExchangeText", design.ExchangeText(francs)},
		{"Decimal", design.Decimal(1_960_000_000, 8)}, {"Percent", design.Percent(310)},
		{"Months", design.Months(ctx, 23)}, {"Bytes", design.Bytes(ctx, 3_200_000_000)},
		{"Clock", design.Clock(ctx, now)}, {"Moment", design.Moment(ctx, now.AddDate(0, 0, -1), now)},
		{"ShortMonth", design.ShortMonth(now)}, {"ValueText", design.ValueText(ctx, true)},
	}
	return design.Page(ctx, design.PageOpts{Title: kit.Lit("Values"), Body: func(ctx context.Context) h.Node {
		items := make([]widgets.Description, len(list))
		for i, line := range list {
			items[i] = widgets.Description{Term: kit.Lit(line.part), Value: kit.Lit(line.text)}
		}
		return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Items: items, Inline: true})
	}})
}

func beside(ctx context.Context, _ *router.Context) h.Node {
	return design.Page(ctx, design.PageOpts{Title: kit.Lit("Your workshop"), Body: func(ctx context.Context) h.Node {
		return h.Fragment(
			design.OpeningPart(ctx, rx.Const(&design.Opening{Answer: []design.Sentence{design.Written(
				design.Word("", "The workshop has made "), design.Figure("", "$1,240", design.Good), design.Word("", " since spring, more than it cost."),
			)}})),
			design.Beside(ctx,
				func(ctx context.Context) h.Node {
					return panel(ctx, "What came in", "Two stools, a bench and the repair of a chair.")
				},
				func(ctx context.Context) h.Node {
					return h.Fragment(panel(ctx, "What it cost", "Oak, oil and a new blade."), panel(ctx, "Still to come", "The table for Ana."))
				}),
		)
	}})
}

func panel(ctx context.Context, title, text string) h.Node {
	return design.Panel(ctx, widgets.PanelOpts{Title: kit.Lit(title), Body: func(context.Context) h.Node { return h.P(h.T(text)) }})
}

func steps(ctx context.Context, rc *router.Context) h.Node {
	step := func(t *rx.Track) string {
		if rc.Query(t, "step") == "2" {
			return "2"
		}
		return "1"
	}
	return design.Page(ctx, design.PageOpts{
		Title: kit.Lit("Set up"), Step: step,
		Opening: func(t *rx.Track) *design.Opening {
			if step(t) == "2" {
				return &design.Opening{Answer: []design.Sentence{design.Written(design.Word("", "Now add the account you pay from."))}}
			}
			return &design.Opening{Answer: []design.Sentence{design.Written(design.Word("", "You count in "), design.Figure("", "US dollars", design.Plain), design.Word("", "."))}}
		},
		Body: func(ctx context.Context) h.Node {
			return h.Div(design.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Next"), OnClick: func() { rc.SetQuery("step", "2") }}))
		},
	})
}
