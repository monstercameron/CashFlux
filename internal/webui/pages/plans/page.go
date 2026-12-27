// SPDX-License-Identifier: MIT

// Package plans is the page that compares the free app with Cloud, the paid add-on.
package plans

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/cloudoffer"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Page returns the page on the settings area, which knows whether somebody has a subscription and
// what this version of the app can do. Without the area the page says what is true for everybody.
func Page(area settings.API) router.PageFunc {
	return func(ctx context.Context, _ *router.Context) h.Node {
		phone := observers.MatchMedia(ctx, ds.BelowMD)
		data := design.Read(ctx, func(ctx context.Context) (facts, error) { return ask(ctx, area) })
		return design.Page(ctx, design.PageOpts{
			Title: kit.Msg("web.plans.title"),
			Opening: func(t *rx.Track) *design.Opening {
				now, ok := data.Get(t)
				if !ok {
					return nil
				}
				return &design.Opening{Answer: answer(ctx, now)}
			},
			Body: func(ctx context.Context) h.Node {
				return design.Load(ctx, design.LoadOpts[facts]{Data: data, Lines: 8, View: func(ctx context.Context, now rx.Getter[facts]) h.Node {
					return h.Key(now, func(ctx context.Context, now facts) h.Node { return body(ctx, phone, now) })
				}})
			},
		})
	}
}

// body is a table where there is room to compare, and one card for each plan on a phone.
func body(ctx context.Context, phone rx.Getter[bool], now facts) h.Node {
	return h.Fragment(
		h.IfElse(phone,
			func(ctx context.Context) h.Node { return cards(ctx, now) },
			func(ctx context.Context) h.Node { return table(ctx, now) }),
		h.If(func(*rx.Track) bool { return now.sync }, ownServer))
}

// line is one thing the plans are compared by.
type line struct {
	id          string
	name        kit.Text
	free, cloud func(context.Context) h.Node
}

// lines has the prices first, and leaves out what this version of the app cannot do.
func lines(now facts) []line {
	offer := now.plan.Offer
	hasOffer := now.plan.CanSubscribe && offer.Valid()
	// Strong, so that it stands out from "Not included" at a glance.
	included := words(true, kit.Msg("web.plans.included"))
	both := func(id string) line { return line{id, kit.Msg("web.plans." + id), included, included} }
	cost := words(false, kit.Msg("web.plans.cloud.closed"))
	if hasOffer {
		offer = offer.Normalize()
		// Both prices look the same: the dearer way to pay is no small print.
		cost = words(true, price("web.plans.price.year", offer.Year), price("web.plans.price.month", offer.Month))
	}
	var out []line
	// Whoever has Cloud does not read that nobody can get it.
	if hasOffer || !now.onCloud() {
		freeCurrency := cloudoffer.Current().Year.Currency
		if hasOffer {
			freeCurrency = offer.Year.Currency
		}
		out = append(out, line{"price", kit.Msg("web.plans.price"), words(true, price("web.plans.price.free", money.Zero(freeCurrency))), cost})
	}
	out = append(out, both("budgets"), both("planning"))
	if now.ai {
		out = append(out, both("ai"))
	}
	sync := "web.plans.sync.no"
	if now.sync {
		sync = "web.plans.sync.own"
	}
	return append(out,
		line{"sync", kit.Msg("web.plans.sync"), words(false, kit.Msg(sync)), included},
		line{"data", kit.Msg("web.plans.data"), words(false, kit.Msg("web.plans.data.free")), words(false, kit.Msg("web.plans.data.cloud"))},
		line{"files", kit.Msg("web.plans.files"), words(false, kit.Msg("web.plans.files.free")), words(false, kit.Msg("web.plans.files.cloud"))},
		line{"account", kit.Msg("web.plans.account"), words(false, kit.Msg("web.plans.account.free")), words(false, kit.Msg("web.plans.account.cloud"))})
}

func price(key string, m money.Money) kit.Text {
	return kit.Msg(key, i18n.Str("price", design.AmountText(m)))
}

// words are texts below each other.
func words(strong bool, texts ...kit.Text) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node {
		var out []h.Item
		for _, text := range texts {
			if strong {
				out = append(out, h.Div(ds.Strong, text.Node(ctx)))
			} else {
				out = append(out, h.Div(text.Node(ctx)))
			}
		}
		return h.Fragment(out...)
	}
}

func table(ctx context.Context, now facts) h.Node {
	free, cloud := kit.Msg("web.plans.free"), kit.Msg("web.plans.cloud")
	switch {
	case now.onFree():
		free = kit.Msg("web.plans.free.yours")
	case now.onCloud():
		cloud = kit.Msg("web.plans.cloud.yours")
	}
	return design.Panel(ctx, widgets.PanelOpts{Body: func(ctx context.Context) h.Node {
		return widgets.Table(ctx, widgets.TableOpts[line]{
			Common: kit.Common{AriaLabel: kit.Msg("web.plans.compare")}, Rows: rx.NewEqual(lines(now), nil), Ruled: true,
			Key: func(l line) string { return l.id },
			Columns: []widgets.Column[line]{
				{ID: "what", Title: kit.Msg("web.plans.what"), RowHeader: true, Cell: func(ctx context.Context, l line) h.Node { return l.name.Node(ctx) }},
				{ID: "free", Title: free, Cell: func(ctx context.Context, l line) h.Node { return l.free(ctx) }},
				{ID: "cloud", Title: cloud, Cell: func(ctx context.Context, l line) h.Node { return l.cloud(ctx) }},
			},
		})
	}})
}

// cards gives both plans the same shape, so that neither is pushed.
func cards(ctx context.Context, now facts) h.Node {
	card := func(title string, yours bool, value func(line) func(context.Context) h.Node) h.Node {
		if yours {
			title += ".yours"
		}
		return design.Panel(ctx, widgets.PanelOpts{Title: kit.Msg(title), HeadingLevel: 2, Body: func(ctx context.Context) h.Node {
			var items []widgets.Description
			for _, l := range lines(now) {
				items = append(items, widgets.Description{Term: l.name, Content: value(l)})
			}
			return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: items})
		}})
	}
	return h.Fragment(
		card("web.plans.free", now.onFree(), func(l line) func(context.Context) h.Node { return l.free }),
		card("web.plans.cloud", now.onCloud(), func(l line) func(context.Context) h.Node { return l.cloud }))
}

// ownServer is what works today for somebody with more than one device.
func ownServer(ctx context.Context) h.Node {
	return widgets.SpecSection(ctx, widgets.SpecSectionOpts{
		Title: kit.Msg("web.plans.selfHost"), HeadingWidth: widgets.HeadingWidthCompact, RuleStyle: widgets.RuleSubtle,
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(
				h.P(ds.Prose, kit.Msg("web.plans.selfHost.text").Node(ctx)),
				h.Div(kit.Link(ctx, kit.LinkOpts{Label: kit.Msg("web.plans.selfHost.link"), Href: "/settings?view=cloud"})))
		},
	})
}
