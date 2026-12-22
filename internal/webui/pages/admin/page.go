// SPDX-License-Identifier: MIT

// Package admin is the page for the people who run a CashFlux server. It only shows: page.go holds
// the frame and what stands there for somebody who may not look, waiting.go, users.go and
// server.go the parts, copy.go the wording.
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

// checked is an answer with the round it was asked for in.
type checked struct {
	admin.Overview
	round int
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
		p.overview = design.ReadBy(ctx, p.round.Get, func(ctx context.Context, round int) (checked, error) {
			overview, err := area.Overview(ctx)
			return checked{overview, round}, err
		})
		return design.Page(ctx, design.PageOpts{
			Title:   kit.Msg("web.admin.title"),
			MoreFn:  p.more,
			Opening: p.opening,
			Body: func(ctx context.Context) h.Node {
				return design.Load(ctx, design.LoadOpts[checked]{Data: p.overview, Lines: 4, View: p.body})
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

func (p *page) more(t *rx.Track) []widgets.MenuEntry {
	switch p.access(t) {
	case "", admin.NoServer:
		return nil
	}
	return []widgets.MenuEntry{{ID: "again", Label: kit.Msg("web.admin.again"), OnSelect: func() {
		p.area.Forget()
		p.round.Set(p.round.Peek() + 1)
	}}}
}

func (p *page) opening(t *rx.Track) *design.Opening {
	if p.access(t) != admin.Granted {
		return nil
	}
	now, _ := p.overview.Get(t)
	return &design.Opening{Answer: answer(now.Overview), Links: []widgets.Action{{
		ID: "console", Label: kit.Msg("web.admin.console"), Href: now.ConsoleURL,
		Attrs: []h.Item{h.Attr("target", "_blank"), h.Attr("rel", "noopener")},
	}}}
}

func answer(now admin.Overview) []design.Sentence {
	users := design.Say("web.admin.answer.noUsers")
	if now.Users > 0 {
		users = design.SayCount("web.admin.answer.users", now.Users, number(now.Users))
	}
	switch {
	case now.Waiting == nil:
		return []design.Sentence{users, design.Say("web.admin.answer.unchecked")}
	case now.Waiting.Count == 0:
		return []design.Sentence{design.Say("web.admin.answer.none"), users}
	}
	return []design.Sentence{design.SayCount("web.admin.answer.waiting", now.Waiting.Count, number(now.Waiting.Count)), users}
}

func number(n int) design.Part {
	return design.Figure("number", design.Decimal(int64(n), 0), design.Plain)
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
	admin.Refused:     nothing("refused", widgets.Action{ID: "home", Label: kit.Msg("web.admin.refused.do"), Href: "/"}),
	admin.Unsupported: nothing("unsupported"),
}

func nothing(why string, actions ...widgets.Action) widgets.EmptyOpts {
	return widgets.EmptyOpts{
		HeadingLevel: 2, Actions: actions,
		Title: kit.Msg("web.admin." + why + ".title"), Text: kit.Msg("web.admin." + why + ".text"),
	}
}
