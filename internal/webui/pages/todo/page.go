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
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// todo is the page while it is open.
type todo struct {
	area   tasks.API
	rc     *router.Context
	look   rx.Getter[look]
	data   *design.Data[sheet]
	opened *design.Data[record]
	do     *design.Command
	// folded holds the groups a person closed. They are open again on the next visit.
	folded    *rx.Signal[[]string]
	suggested *design.Data[[]tasks.Suggestion]
	// fewer is whether a person folded the suggestions, once they did either.
	fewer *rx.Signal[*bool]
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
		p := &todo{area: area, rc: rc, look: lookAt(rc), do: design.NewCommand(ctx), folded: rx.NewEqual(nil, sameIDs), fewer: rx.New[*bool](nil)}
		p.data = design.ReadBy(ctx, p.look, func(ctx context.Context, asked look) (sheet, error) {
			page, err := area.Page(ctx, asked.view())
			return sheet{asked, page}, err
		})
		p.suggested = design.Read(ctx, area.Suggestions)
		p.opened = design.ReadBy(ctx, panelAt(rc), p.record)
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Title:    kit.Msg("web.todo.title"),
				Main:     &widgets.Action{ID: "add", Label: kit.Msg("web.todo.form.add"), OnClick: p.addNew},
				MainWhen: design.Field(p.data, func(s sheet) bool { return s.CanEdit }),
				ViewOnly: func(t *rx.Track) bool { s, ok := p.data.Get(t); return ok && !s.CanEdit },
				Opening:  func(t *rx.Track) *design.Opening { s, _ := p.data.Get(t); return opening(ctx, s.Page) },
				Body:     p.body,
			}),
			p.drawer(ctx),
		)
	}
}

func (p *todo) addNew() { p.open(panel{openVerb, design.OpenNew}) }

func (p *todo) body(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[sheet]{Data: p.data, Lines: 8, View: p.evidence})
}
