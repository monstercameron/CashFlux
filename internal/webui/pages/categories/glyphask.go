// SPDX-License-Identifier: MIT

package categories

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// glyphAsk suggests a glyph for the category of a form. It says what would be sent to the service, and sends
// it only when the person agrees.
type glyphAsk struct {
	*page
	id     string
	choose func(string)
	// offer is what waits for a yes, and nil while nothing does.
	offer *rx.Signal[*categories.Offer]
	busy  *rx.Signal[bool]
	wrong *rx.Signal[string]
}

func (p *page) glyphAsk(id string, choose func(string)) *glyphAsk {
	return &glyphAsk{page: p, id: id, choose: choose, offer: rx.New[*categories.Offer](nil), busy: rx.New(false), wrong: rx.New("")}
}

// button starts the question. It sends nothing.
func (a *glyphAsk) button(ctx context.Context) h.Node {
	return design.Button(ctx, kit.ButtonOpts{
		Common: kit.Common{ID: "glyph-suggest", Disabled: func(t *rx.Track) bool { return a.offer.Get(t) != nil }},
		Label:  kit.Msg("web.categories.form.glyphSuggest"), Variant: kit.Secondary, Busy: a.busy.Get, OnClick: func() { a.look(ctx) },
	})
}

// question shows what would be sent, and what went wrong the last time.
func (a *glyphAsk) question(ctx context.Context) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return h.Key(a.offer.Get, func(ctx context.Context, o *categories.Offer) h.Node {
				if o == nil {
					return h.Fragment()
				}
				return a.asks(ctx, *o)
			})
		},
		func(ctx context.Context) h.Node { return iconsWrong(a.wrong) },
	}})
}

func (a *glyphAsk) asks(ctx context.Context, o categories.Offer) h.Node {
	button := func(id, label string, variant kit.Variant, press func()) func(context.Context) h.Node {
		return func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: id}, Label: kit.Msg(label), Variant: variant, OnClick: press})
		}
	}
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: append(iconsSent(o),
		func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
				button("glyph-send", "web.categories.icons.sendName", kit.Primary, func() { a.send(ctx, o) }),
				button("glyph-not", "web.categories.icons.cancel", kit.Ghost, func() { a.offer.Set(nil) }),
			}})
		},
	)})
}

// look asks what sending the name would mean.
func (a *glyphAsk) look(ctx context.Context) {
	a.run(ctx, func(ctx context.Context) error {
		offer, err := a.area.OfferIcons(ctx, []string{a.id})
		switch {
		case err != nil:
			return err
		case offer.Blocked != "":
			a.wrong.Set(i18n.T(ctx, "web.categories.icons.blocked."+string(offer.Blocked)))
		case offer.Agreed == "":
			a.wrong.Set(i18n.T(ctx, "web.categories.form.glyphSuggestFailed"))
		default:
			a.offer.Set(&offer)
		}
		return nil
	})
}

// send asks the service. An agreement is good for one time only, so the question goes either way.
func (a *glyphAsk) send(ctx context.Context, o categories.Offer) {
	a.run(ctx, func(ctx context.Context) error {
		a.offer.Set(nil)
		proposals, err := a.area.ProposeIcons(ctx, []string{a.id}, o.Agreed)
		if err != nil {
			return err
		}
		if len(proposals) == 0 {
			a.wrong.Set(i18n.T(ctx, "web.categories.icons.proposals.none"))
			return nil
		}
		a.choose(proposals[0].NewIcon)
		return nil
	})
}

func (a *glyphAsk) run(ctx context.Context, do func(context.Context) error) {
	if a.busy.Peek() {
		return
	}
	a.busy.Set(true)
	a.wrong.Set("")
	app.Go(ctx, func(ctx context.Context) {
		defer a.busy.Set(false)
		if err := do(ctx); err != nil {
			a.wrong.Set(design.Use(ctx).Problem(err))
		}
	})
}
