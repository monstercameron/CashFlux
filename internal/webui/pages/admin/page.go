// SPDX-License-Identifier: MIT

// Package admin is the page for the people who run a CashFlux server. It only shows: page.go holds
// the frame and what stands there for somebody who may not look, answer.go whether the server is all
// right, waiting.go, users.go and server.go the parts, example_preview.go a made-up server for previews, copy.go the wording.
//
// The server decides who may look, with every answer. What the page hides protects nothing.
package admin

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/admin"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// page is the page while it is open.
type page struct {
	area     admin.API
	rc       *router.Context
	overview *design.Data[checked]
	// round goes up with every press on "Check again". Everything loads again then.
	round *rx.Signal[int]
	lost  *rx.Signal[loss]
	// longer is how much of the list of users was asked for.
	longer *rx.Signal[admin.View]
}

// loss is why the server let the person look at its state but no longer at its users. It counts
// until a later round lets them in, so that nothing they may not see comes back in between.
type loss struct {
	access admin.Access
	round  int
}

// Page returns the page on the admin area.
func Page(area admin.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		p := &page{area: area, rc: rc, round: rx.New(0), lost: rx.New(loss{}), longer: rx.New(admin.View{})}
		p.overview = design.ReadBy(ctx, p.round.Get, p.check())
		return design.Page(ctx, design.PageOpts{
			Title:   kit.Msg("web.admin.title"),
			Opening: func(t *rx.Track) *design.Opening { return p.opening(ctx, t) },
			Body: func(ctx context.Context) h.Node {
				return h.Fragment(exampleNote(ctx), design.Load(ctx, design.LoadOpts[checked]{Data: p.overview, Lines: 4, View: p.body}))
			},
		})
	}
}

// access is what the server said last about whether the person may look.
func (p *page) access(t *rx.Track) admin.Access {
	now, _ := p.overview.Get(t)
	if lost := p.lost.Get(t); lost.access != "" && lost.round >= now.round {
		return lost.access
	}
	return now.Access
}

func (p *page) body(ctx context.Context, now rx.Getter[checked]) h.Node {
	overview := func(t *rx.Track) admin.Overview { return now(t).Overview }
	return h.Key(p.access, func(ctx context.Context, access admin.Access) h.Node {
		if access == admin.Granted {
			return p.parts(ctx, overview)
		}
		if why, known := closed[access]; known {
			return widgets.EmptyState(ctx, why)
		}
		return h.Fragment()
	})
}

// again asks the server for everything, past what is kept.
func (p *page) again() {
	p.area.Forget()
	p.round.Set(p.round.Peek() + 1)
}

// parts are what an owner sees. Where there is room the figures stand beside the users, otherwise
// below them.
func (p *page) parts(ctx context.Context, overview rx.Getter[admin.Overview]) h.Node {
	narrow := observers.MatchMedia(ctx, ds.BelowLG)
	below := func(ctx context.Context) h.Node { return server(ctx, overview, 2) }
	return h.Fragment(
		h.If(func(t *rx.Track) bool { w := overview(t).Waiting; return w != nil && w.Count > 0 }, func(ctx context.Context) h.Node {
			return waiting(ctx, overview)
		}),
		h.IfElse(func(t *rx.Track) bool { return overview(t).Users > 0 }, func(context.Context) h.Node {
			return h.IfElse(narrow, func(ctx context.Context) h.Node {
				return h.Fragment(p.users(ctx), below(ctx))
			}, func(ctx context.Context) h.Node {
				return widgets.Grid(ctx, widgets.GridOpts{Columns: 3, Gap: widgets.GapLG, Items: []widgets.GridItem{
					{Body: p.users, Span: 2}, {Body: func(ctx context.Context) h.Node { return server(ctx, overview, 1) }},
				}})
			})
		}, below))
}

// closed says why there is nothing to see, and what can be done about it.
var closed = map[admin.Access]widgets.EmptyOpts{
	admin.NoServer:    nothing("noServer", widgets.Action{ID: "connect", Label: kit.Msg("web.admin.noServer.do"), Href: "/settings?view=cloud"}),
	admin.SignedOut:   nothing("signedOut", widgets.Action{ID: "signIn", Label: kit.Msg("web.admin.signedOut.do"), Href: "/settings?view=cloud"}),
	admin.Refused:     nothing("refused", home),
	admin.Unsupported: nothing("unsupported", home),
}

var home = widgets.Action{ID: "home", Label: kit.Msg("web.admin.home"), Href: "/"}

func nothing(why string, actions ...widgets.Action) widgets.EmptyOpts {
	return widgets.EmptyOpts{
		HeadingLevel: 2, Actions: actions,
		Title: kit.Msg("web.admin." + why + ".title"), Text: kit.Msg("web.admin." + why + ".text"),
	}
}
