// SPDX-License-Identifier: MIT

// Package plans is the page that compares the free app with Cloud, the paid add-on.
package plans

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/cloudoffer"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Page returns the page. It reads nothing, so it has nothing to wait for and works offline.
func Page() router.PageFunc {
	return func(ctx context.Context, _ *router.Context) h.Node {
		return design.Page(ctx, design.PageOpts{
			Title: kit.Msg("web.plans.title"),
			Opening: func(*rx.Track) *design.Opening {
				return &design.Opening{Answer: []design.Sentence{
					design.Say("web.plans.answer", design.Figure("price", nothing(), design.Plain)),
				}}
			},
			Body: body,
		})
	}
}

// nothing is the price of the free app, in the currency Cloud is sold in.
func nothing() string { return design.AmountText(money.Zero(cloudoffer.Current().Year.Currency)) }

// body gives both plans the same shape, so that neither is pushed.
func body(ctx context.Context) h.Node {
	return h.Fragment(
		widgets.Stack(ctx, widgets.StackOpts{Grid: true, Responsive: widgets.ResponsiveColumns{Base: 1, MD: 2}, Items: []func(context.Context) h.Node{free, cloud}}),
		h.P(ds.Prose, kit.Msg("web.plans.local").Node(ctx)),
		h.P(ds.Prose, kit.Msg("web.plans.selfHost").Node(ctx)),
		h.Div(kit.Link(ctx, kit.LinkOpts{Label: kit.Msg("web.plans.settings"), Href: "/settings?view=cloud"})),
	)
}

func free(ctx context.Context) h.Node {
	return plan(ctx, "web.plans.free", "web.plans.free.tagline",
		[]kit.Text{kit.Msg("web.plans.free.price", i18n.Str("price", nothing()))},
		"web.plans.free.budgets", "web.plans.free.planning", "web.plans.free.ai", "web.plans.free.account")
}

func cloud(ctx context.Context) h.Node {
	offer := cloudoffer.Current()
	return plan(ctx, "web.plans.cloud", "web.plans.cloud.closed",
		[]kit.Text{
			kit.Msg("web.plans.cloud.year", i18n.Str("price", design.AmountText(offer.Year))),
			kit.Msg("web.plans.cloud.month", i18n.Str("price", design.AmountText(offer.Month))),
		},
		"web.plans.cloud.everything", "web.plans.cloud.sync")
}

// plan sets every price in the same size: the dearer way to pay is no small print.
func plan(ctx context.Context, title, note string, prices []kit.Text, features ...string) h.Node {
	return widgets.Panel(ctx, widgets.PanelOpts{
		Title: kit.Msg(title), Subtitle: kit.Msg(note), HeadingLevel: 2,
		Body: func(ctx context.Context) h.Node {
			var items []h.Item
			for _, price := range prices {
				items = append(items, h.P(ds.Prose, h.Strong(price.Node(ctx))))
			}
			var list []widgets.ListItem
			for _, feature := range features {
				list = append(list, widgets.ListItem{ID: feature, Label: kit.Msg(feature), Icon: string(widgets.IconCheck)})
			}
			items = append(items, widgets.List(ctx, widgets.ListOpts{Label: kit.Msg(title + ".includes"), Items: list}))
			return h.Fragment(items...)
		},
	})
}
