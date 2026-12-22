// SPDX-License-Identifier: MIT

// Package dashboard is Home: what the household can spend, what needs attention and where things
// stand. See docs/port/design/dashboard.md. What needs attention, one member's figures
// and arranging the tiles follow.
package dashboard

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// home is the page while it is open.
type home struct {
	area dashboard.API
	data *design.Data[dashboard.Page]
	do   *design.Command
}

// Page returns the page on the dashboard area.
func Page(area dashboard.API) router.PageFunc {
	return func(ctx context.Context, _ *router.Context) h.Node {
		p := &home{area: area, do: design.NewCommand(ctx)}
		p.data = design.Read(ctx, p.read)
		// On a phone the bar at the bottom has this button.
		phone := observers.MatchMedia(ctx, ds.BelowMD)
		return design.Page(ctx, design.PageOpts{
			Title:    kit.Msg("web.dashboard.title"),
			Main:     &widgets.Action{ID: "add", Label: kit.Msg("web.dashboard.add"), Href: "/transactions?open=new"},
			MainWhen: func(t *rx.Track) bool { s, _ := p.data.Get(t); return s.CanEdit && !s.Empty && !phone(t) },
			ViewOnly: func(t *rx.Track) bool { s, ok := p.data.Get(t); return ok && !s.CanEdit },
			Opening:  func(t *rx.Track) *design.Opening { s, _ := p.data.Get(t); return opening(ctx, s) },
			Body:     p.body,
		})
	}
}

func (p *home) read(ctx context.Context) (dashboard.Page, error) {
	return p.area.Page(ctx, dashboard.View{})
}

func (p *home) body(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[dashboard.Page]{Data: p.data, Lines: 8, View: func(ctx context.Context, page rx.Getter[dashboard.Page]) h.Node {
		empty := func(t *rx.Track) bool { return page(t).Empty }
		return h.Fragment(
			h.If(empty, p.welcome),
			h.If(func(t *rx.Track) bool { return starting(page(t)) }, p.setup),
			h.If(func(t *rx.Track) bool { return !empty(t) }, p.tiles))
	}})
}
