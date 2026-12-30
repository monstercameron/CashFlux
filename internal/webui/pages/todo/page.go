// SPDX-License-Identifier: MIT

// Package todo is the page that says whether anything is late and what is next. page.go holds the
// page, look.go what its address asks for, commands.go what a press does, and copy.go the wording.
package todo

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/stopgap"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// todo is the page while it is open.
type todo struct {
	area   tasks.API
	rc     *router.Context
	look   rx.Getter[look]
	wide   rx.Getter[bool]
	data   *design.Data[sheet]
	opened *design.Data[record]
	do     *design.Command
	// folded holds the groups a person closed. They are open again on the next visit.
	folded      *rx.Signal[[]string]
	nearSuggest *rx.Signal[bool]
	suggested   *design.Data[suggestResult]
	// fewer is whether a person folded the suggestions, once they did either.
	fewer *rx.Signal[*bool]
	// chosen are the rows a person selected. Each time the list opens it begins with none.
	chosen *design.Selection
}

// suggestResult distinguishes suggestions not yet loaded from an empty answer.
type suggestResult struct {
	loaded bool
	items  []tasks.Suggestion
}

// sheet is what the kernel returned, with what it was asked for. While another view loads, the
// page keeps showing the one before in its own shape.
type sheet struct {
	look look
	tasks.Page
}

// Page returns the page on the tasks area.
func Page(area tasks.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		p := &todo{
			area: area, rc: rc, look: lookAt(rc), wide: design.WideSplit(ctx),
			do: design.NewCommand(ctx), folded: rx.NewEqual(nil, sameIDs),
			nearSuggest: rx.New(false), fewer: rx.New[*bool](nil),
		}
		p.data = design.ReadBy(ctx, p.look, func(ctx context.Context, asked look) (sheet, error) {
			page, err := area.Page(ctx, asked.view())
			return sheet{asked, page}, err
		})
		// Defer suggestions until after the first paint, and only when the user can edit on the
		// list view and the suggestions slot is beside the list or near the viewport.
		afterPaint := rx.New(false)
		stopgap.AfterFirstPaint(ctx, func() {
			if ctx.Err() == nil {
				afterPaint.Set(true)
			}
		})
		suggestAsked := func(t *rx.Track) bool {
			if !afterPaint.Get(t) {
				return false
			}
			s, ok := p.data.Get(t)
			if !ok || !s.CanEdit || s.look.layout != tasks.List {
				return false
			}
			return p.wide(t) || p.nearSuggest.Get(t)
		}
		p.suggested = design.ReadBy(ctx, suggestAsked, func(ctx context.Context, asked bool) (suggestResult, error) {
			if !asked {
				return suggestResult{}, nil
			}
			items, err := area.Suggestions(ctx)
			if err != nil {
				return suggestResult{}, err
			}
			return suggestResult{loaded: true, items: items}, nil
		})
		p.opened = design.ReadBy(ctx, panelAt(rc), p.record)
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Title: kit.Msg("web.todo.title"),
				Scope: func(ctx context.Context) h.Node {
					return design.MemberFilter(ctx, rc, design.Field(p.data, members))
				},
				MoreFn:   design.Field(p.data, p.more),
				ViewOnly: func(t *rx.Track) bool { s, ok := p.data.Get(t); return ok && !s.CanEdit },
				Opening:  func(t *rx.Track) *design.Opening { s, _ := p.data.Get(t); return opening(ctx, s.Page) },
				Body:     p.body,
			}),
			p.drawer(ctx),
		)
	}
}

func members(s sheet) []design.MemberChoice {
	out := make([]design.MemberChoice, len(s.Members))
	for i, member := range s.Members {
		out[i] = design.MemberChoice{ID: member.ID, Name: member.Name}
	}
	return out
}

// more are the two ways to add that need more than one line.
func (p *todo) more(s sheet) []widgets.MenuEntry {
	if !s.CanEdit {
		return nil
	}
	return []widgets.MenuEntry{
		{ID: "details", Label: kit.Msg("web.todo.more.details"), OnSelect: func() { p.open(panel{openVerb, design.OpenNew}) }},
		{ID: "checklist", Label: kit.Msg("web.todo.list.title"), OnSelect: func() { p.open(panel{openVerb, openChecklists}) }},
	}
}

func (p *todo) body(ctx context.Context) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		p.quickAdd,
		func(ctx context.Context) h.Node {
			return design.Load(ctx, design.LoadOpts[sheet]{Data: p.data, Lines: 8, View: p.evidence})
		},
	}})
}
