// SPDX-License-Identifier: MIT

// Package planning is the page that says what would happen: how long the cash lasts, whether a
// purchase fits, where the next year leads and how long savings last after work.
//
// page.go holds the frame and its four views, look.go what the address asks for. Each view has a file
// with its answer and its evidence: cash.go with its picture in cashpicture.go, purchase.go, year.go
// and retirement.go. plans.go and planform.go are the drawers of a saved plan, basis.go says how a
// view was estimated, words.go and copy.go hold the wording.
package planning

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// planner is the page while it is open. The open view fills in its head: the others are not read.
type planner struct {
	area    planning.API
	rc      *router.Context
	opening *rx.Signal[*design.Opening]
	access  *rx.Signal[access]
}

// access is what the member may do, as soon as a view has loaded.
type access int

const (
	unknown access = iota
	looks
	edits
)

// Page returns the page on the planning area.
func Page(area planning.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		p := &planner{area: area, rc: rc, opening: rx.New[*design.Opening](nil), access: rx.New(unknown)}
		view := viewOf(rc)
		return design.Page(ctx, design.PageOpts{
			Title:    kit.Msg("web.planning.title"),
			Main:     &widgets.Action{ID: "add", Label: kit.Msg("web.planning.form.add"), Href: openHref(design.OpenNew)},
			MainWhen: func(t *rx.Track) bool { return p.access.Get(t) == edits && view(t) == viewYear },
			ViewOnly: func(t *rx.Track) bool { return p.access.Get(t) == looks },
			Opening:  p.opening.Get,
			Tabs:     p.tabs(ctx, view),
		})
	}
}

// tabs are the four questions. What was tried in one means nothing in another, and neither does its
// answer.
func (p *planner) tabs(ctx context.Context, view rx.Getter[string]) *widgets.TabsOpts {
	chosen := rx.New(viewCash)
	rx.WatchSync(ctx, func(t *rx.Track) {
		name := view(t)
		if name != chosen.Get(rx.Untracked()) {
			p.opening.Set(nil)
		}
		chosen.Set(name)
	})
	tab := func(name string, body func(context.Context) h.Node) widgets.Tab {
		return widgets.Tab{ID: name, Label: kit.Msg("web.planning.view." + name), Body: body}
	}
	return &widgets.TabsOpts{
		Common: kit.Common{ID: viewKey}, Label: kit.Msg("web.planning.view"), Value: chosen, PanelInset: widgets.TabPanelInsetNone,
		OnChange: func(name string) {
			if name == viewCash {
				name = ""
			}
			p.show(map[string]string{viewKey: name, daysKey: "", amountKey: "", monthKey: ""})
		},
		Tabs: []widgets.Tab{tab(viewCash, p.cash), tab(viewPurchase, p.purchase), tab(viewYear, p.year), tab(viewRetirement, p.retirement)},
	}
}

// scene is one view: what it reads, what it says first and what it shows.
type scene[T any] struct {
	data    *design.Data[T]
	opening func(context.Context, T) *design.Opening
	canEdit func(T) bool
	lines   int
	// kind changes when other parts are needed, and with it they are drawn anew.
	kind func(T) string
	body func(ctx context.Context, kind string, value rx.Getter[T]) h.Node
}

// play draws a view and keeps the head of the page up to date with it.
func play[T any](ctx context.Context, p *planner, s scene[T]) h.Node {
	rx.WatchSync(ctx, func(t *rx.Track) {
		value, loaded := s.data.Get(t)
		if !loaded {
			p.opening.Set(nil)
			return
		}
		p.opening.Set(s.opening(ctx, value))
		if s.canEdit(value) {
			p.access.Set(edits)
		} else {
			p.access.Set(looks)
		}
	})
	return design.Load(ctx, design.LoadOpts[T]{Data: s.data, Lines: s.lines, View: func(ctx context.Context, value rx.Getter[T]) h.Node {
		return h.Key(func(t *rx.Track) string { return s.kind(value(t)) }, func(ctx context.Context, kind string) h.Node {
			return s.body(ctx, kind, value)
		})
	}})
}

// nothingYet stands in for a view without anything to work with.
func (p *planner) nothingYet(ctx context.Context, key, href string) h.Node {
	return h.Key(p.access.Get, func(ctx context.Context, can access) h.Node {
		o := widgets.EmptyOpts{Title: kit.Msg("web.planning." + key + ".title"), Text: kit.Msg("web.planning." + key + ".text"), HeadingLevel: 2}
		if can == edits {
			o.Actions = []widgets.Action{{ID: "start", Label: kit.Msg("web.planning." + key + ".add"), Href: href}}
		}
		return widgets.EmptyState(ctx, o)
	})
}

// column puts parts under one another, and columns side by side where there is room.
func column(ctx context.Context, parts ...func(context.Context) h.Node) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Items: parts})
}

func columns(ctx context.Context, parts ...func(context.Context) h.Node) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Grid: true, Responsive: widgets.ResponsiveColumns{Base: 1, MD: 1, LG: 2}, Items: parts})
}

func panel(id string, title string, body func(context.Context) h.Node, actions ...widgets.Action) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node {
		o := widgets.PanelOpts{Common: kit.Common{ID: id}, HeaderActions: actions, Body: body}
		if title != "" {
			o.Title, o.HeadingLevel = kit.Msg(title), 2
		}
		return widgets.Panel(ctx, o)
	}
}
