// SPDX-License-Identifier: MIT

// Package dashboard is Home, the page that says what can be spent and what needs somebody. page.go
// holds the page, answer.go its first sentence, cash.go the picture of it, needs.go and late.go what
// deserves a look, welcome.go the first view of a new person, setup.go the first steps, board.go the tiles, own.go those of the household, drawers.go what opens beside them, and copy.go the wording.
package dashboard

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Commands are what Home does in other areas. Without one, Home links to the page that has it.
type Commands struct {
	Tasks Tasks
	Start Start
	// Views and CustomTile are for the tiles that a household put on Home itself. Without them those are
	// left out.
	Views      Views
	CustomTile func(ctx context.Context, memberID, tileID string) design.Tile
}

// Tasks does to-dos.
type Tasks interface {
	Complete(ctx context.Context, ids ...string) (tasks.Outcome, error)
}

// home is the page while it is open.
type home struct {
	area    dashboard.API
	others  Commands
	rc      *router.Context
	data    *design.Data[sheet]
	changes *design.Data[dashboard.Changes]
	views   *design.Data[pinned]
	// visit records this visit. unvisited says that it could not be recorded.
	visit     func()
	unvisited *rx.Signal[bool]
	do        *design.Command
	phone     rx.Getter[bool]
}

// sheet is the page and its tiles as they were read together, so that a tile that has just been
// added has its figures.
type sheet struct {
	dashboard.Page
	board dashboard.Arrangement
	// member is whose figures these are. While others load, links still lead to these.
	member string
	// example reports whether the open household is the sample household, loaded alongside Page so
	// the sample notice mounts on the first frame without shifting Home's controls.
	example bool
}

// Page returns the page without the commands of other areas: to-dos are done on their own page.
func Page(area dashboard.API) router.PageFunc { return New(area, Commands{}) }

// New returns the page on the dashboard area.
func New(area dashboard.API, others Commands) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		p := &home{area: area, others: others, rc: rc, do: design.NewCommand(ctx), phone: observers.MatchMedia(ctx, ds.BelowMD)}
		p.data = design.ReadBy(ctx, func(t *rx.Track) string { return rc.Query(t, design.MemberKey) }, p.read)
		p.changes, p.views = p.readChanges(ctx), p.readViews(ctx)
		// On a phone the bar at the bottom has this button.
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Title:    kit.Msg("web.dashboard.title"),
				Scope:    func(ctx context.Context) h.Node { return design.MemberFilter(ctx, rc, design.Field(p.data, members)) },
				Main:     &widgets.Action{ID: "add", Label: kit.Msg("web.dashboard.add"), Href: "/transactions?open=new"},
				MainWhen: func(t *rx.Track) bool { s, _ := p.data.Get(t); return s.CanEdit && !s.Empty && !p.phone(t) },
				MoreFn:   design.Field(p.data, p.more),
				ViewOnly: func(t *rx.Track) bool { s, ok := p.data.Get(t); return ok && !s.CanEdit },
				Opening:  func(t *rx.Track) *design.Opening { s, _ := p.data.Get(t); return p.opening(ctx, s) },
				Body:     p.body,
			}),
			p.drawer(ctx),
		)
	}
}

func (p *home) read(ctx context.Context, member string) (sheet, error) {
	board, err := p.area.Arrangement(ctx)
	if err != nil {
		return sheet{}, err
	}
	page, err := p.area.Page(ctx, dashboard.View{MemberID: member})
	if member != "" && errors.Is(err, kernel.ErrNotFound) {
		// A link may name somebody who has left. MemberFilter then takes them out of the address.
		return p.read(ctx, "")
	}
	var example bool
	if err == nil && p.others.Start != nil {
		example, _ = p.others.Start.IsExample(ctx)
	}
	return sheet{Page: page, board: board, member: member, example: example}, err
}

// readChanges reads what changed once this visit is recorded: only then is it known which visit was
// the one before. Recording the visit runs through Runtime.Visit so that two windows serialize through
// the routines lock; when unset, WhatChanged is read without writing.
func (p *home) readChanges(ctx context.Context) *design.Data[dashboard.Changes] {
	visit := design.Use(ctx).Visit
	arrived, command := rx.New(visit == nil), design.NewCommand(ctx)
	p.unvisited = rx.New(false)
	var mu sync.Mutex
	visiting := false
	p.visit = func() {
		if visit == nil {
			return
		}
		mu.Lock()
		if visiting {
			mu.Unlock()
			return
		}
		visiting = true
		mu.Unlock()
		p.unvisited.Set(false)
		command.Run(design.RunOpts{
			Do: func(ctx context.Context) (kernel.Receipt, error) {
				defer func() {
					mu.Lock()
					visiting = false
					mu.Unlock()
				}()
				receipt, err := visit(ctx, p.area.Visit)
				if err != nil {
					p.unvisited.Set(true)
					return kernel.Receipt{}, nil
				}
				arrived.Set(true)
				return receipt, nil
			},
		})
	}
	p.visit()
	return design.ReadBy(ctx, arrived.Get, func(ctx context.Context, arrived bool) (dashboard.Changes, error) {
		if !arrived {
			return dashboard.Changes{}, nil
		}
		return p.area.WhatChanged(ctx, dashboard.ChangesView{Adjustment: adjustment})
	})
}

func members(s sheet) []design.MemberChoice {
	out := make([]design.MemberChoice, len(s.Members))
	for i, member := range s.Members {
		out[i] = design.MemberChoice(member)
	}
	return out
}

// name returns the name of the member whose figures these are, empty for everyone.
func (s sheet) name() string {
	i := slices.IndexFunc(s.Members, func(m dashboard.Member) bool { return m.ID == s.member })
	if i < 0 {
		return ""
	}
	return s.Members[i].Name
}

func (p *home) more(s sheet) []widgets.MenuEntry {
	if s.Empty {
		return nil
	}
	return []widgets.MenuEntry{
		{ID: "arrange", Label: kit.Msg("web.dashboard.arrange"), OnSelect: func() { p.open(openTiles) }},
		{ID: "look", Label: kit.Msg("web.dashboard.look.title"), OnSelect: func() { p.open(openLook) }},
	}
}

func (p *home) body(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[sheet]{Data: p.data, Lines: 8, View: func(ctx context.Context, page rx.Getter[sheet]) h.Node {
		empty := func(t *rx.Track) bool { return page(t).Empty }
		stage := design.NewStage(ctx, design.StageOptions{Initial: 1, Step: 1})
		return h.Fragment(
			stage.Listeners(),
			h.IfElse(empty, p.welcome, func(ctx context.Context) h.Node { return p.exampleOpen(ctx, page) }),
			p.cash(ctx, stage),
			p.latePayments(ctx),
			h.If(func(t *rx.Track) bool { return page(t).starting() && !empty(t) }, p.setup),
			h.If(func(t *rx.Track) bool { return !empty(t) }, func(ctx context.Context) h.Node {
				return stage.Wrap(ctx, 2, 0, func(ctx context.Context) h.Node {
					return design.BelowOnPhone(ctx, boardLines(p.placed(rx.Untracked())), p.tiles)
				})
			}))
	}})
}

// change runs a command and says what it did. When it fails, the page is read again: a switch that
// was pressed goes back to what is saved.
func (p *home) change(done string, do func(context.Context) (kernel.Receipt, error)) {
	p.do.Queue(design.RunOpts{Done: kit.Msg(done), Do: func(ctx context.Context) (kernel.Receipt, error) {
		receipt, err := do(ctx)
		if err != nil {
			p.data.Reload()
		}
		return receipt, err
	}})
}

func (p *home) completeTask(id string) {
	p.change("web.dashboard.done.task", func(ctx context.Context) (kernel.Receipt, error) {
		out, err := p.others.Tasks.Complete(ctx, id)
		return out.Receipt, err
	})
}
