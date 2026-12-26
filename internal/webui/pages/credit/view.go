// SPDX-License-Identifier: MIT

// Package credit is the view "Cards" of the page Debt: how much of the limits of the credit cards is
// used, and which payments were on time. view.go holds the view, answer.go what it says first,
// course.go the picture, cards.go and payments.go the evidence, and copy.go the wording.
//
// It shows no score, no grade and no gauge. A figure CashFlux makes up must never look like the one
// of a credit bureau.
package credit

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// memberKey is the word of the address for whose cards to show. The page Debt has the filter for it.
const memberKey = "member"

// View draws the view on the credit area. The page Debt draws the title, the views to choose from and
// the drawer of a card around it.
func View(ctx context.Context, rc *router.Context, area credit.API) h.Node {
	return ViewWith(ctx, rc, area, nil)
}

// ViewWith draws the view and lifts its opening into onOpening when non-nil instead of drawing it
// inside the body.
func ViewWith(ctx context.Context, rc *router.Context, area credit.API, onOpening func(*design.Opening)) h.Node {
	data := design.ReadBy(ctx, func(t *rx.Track) string { return rc.Query(t, memberKey) },
		func(ctx context.Context, memberID string) (credit.Page, error) {
			return area.Page(ctx, credit.View{MemberID: memberID})
		})
	lift := onOpening != nil
	if lift {
		language := i18n.Locale(ctx)
		rx.WatchSync(ctx, func(t *rx.Track) {
			_ = language(t)
			p, ok := data.Get(t)
			if !ok || len(p.Cards) == 0 {
				onOpening(nil)
				return
			}
			onOpening(opening(ctx, p))
		})
		rx.OnCleanup(ctx, func() { onOpening(nil) })
	}
	return design.Load(ctx, design.LoadOpts[credit.Page]{Data: data, Lines: 6,
		View: func(ctx context.Context, page rx.Getter[credit.Page]) h.Node { return body(ctx, rc, page, lift) },
	})
}

// contents says which parts there are to draw.
type contents struct {
	empty, canEdit bool
	member         string
}

func body(ctx context.Context, rc *router.Context, page rx.Getter[credit.Page], lift bool) h.Node {
	return h.Key(func(t *rx.Track) contents {
		p := page(t)
		return contents{empty: len(p.Cards) == 0, canEdit: p.CanEdit, member: p.Member}
	}, func(ctx context.Context, c contents) h.Node {
		if c.empty {
			return nothingYet(ctx, rc, c)
		}
		var items []func(context.Context) h.Node
		if !lift {
			items = append(items, func(ctx context.Context) h.Node {
				return design.OpeningPart(ctx, func(t *rx.Track) *design.Opening { return opening(ctx, page(t)) })
			})
		}
		items = append(items,
			func(ctx context.Context) h.Node { return course(ctx, page) },
			func(ctx context.Context) h.Node {
				return beside(ctx,
					func(ctx context.Context) h.Node { return cards(ctx, page) },
					func(ctx context.Context) h.Node { return payments(ctx, page) },
				)
			},
			about,
		)
		return stack(ctx, items...)
	})
}

func stack(ctx context.Context, items ...func(context.Context) h.Node) h.Node {
	return design.Stacked(ctx, items...)
}

// beside puts two parts next to each other where there is room.
func beside(ctx context.Context, items ...func(context.Context) h.Node) h.Node {
	return design.Pair(ctx, items...)
}

func nothingYet(ctx context.Context, rc *router.Context, c contents) h.Node {
	if c.member != "" {
		return design.EmptyState(ctx, widgets.EmptyOpts{
			Title: kit.Msg("web.credit.empty.member", i18n.Str("member", c.member)), HeadingLevel: 2,
			Actions: []widgets.Action{{
				ID: "everyone", Label: kit.Msg("web.credit.empty.everyone"), Variant: kit.Outline,
				OnClick: func() { rc.SetQuery(memberKey, "") },
			}},
		})
	}
	o := widgets.EmptyOpts{Title: kit.Msg("web.credit.empty.title"), Text: kit.Msg("web.credit.empty.text"), HeadingLevel: 2}
	if c.canEdit {
		o.Actions = []widgets.Action{{
			ID: "add", Label: kit.Msg("web.credit.empty.add"), Variant: kit.Outline, Href: "/accounts?open=" + design.OpenNew,
		}}
	}
	return design.EmptyState(ctx, o)
}

// about says in words what a score would only hide.
func about(ctx context.Context) h.Node {
	return kit.Disclosure(ctx, kit.DisclosureOpts{
		Summary: kit.Msg("web.credit.about"), Quiet: true,
		Body: func(ctx context.Context) h.Node {
			var paragraphs []func(context.Context) h.Node
			for _, key := range []string{"paid", "used", "other", "person"} {
				paragraphs = append(paragraphs, func(ctx context.Context) h.Node {
					return h.P(ds.Prose, kit.Msg("web.credit.about."+key).Node(ctx))
				})
			}
			return widgets.Stack(ctx, widgets.StackOpts{Items: paragraphs})
		},
	})
}
