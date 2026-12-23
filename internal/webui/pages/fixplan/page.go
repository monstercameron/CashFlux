// SPDX-License-Identifier: MIT

// Package fixplan is the page that is Fix my finances, which says what to do first. page.go holds
// the page, answer.go the sentence at the top, step.go the step to do now with its evidence in
// evidence.go and its buttons in ways.go, steps.go the path of all steps, drawer.go what opens beside it,
// and copy.go the wording.
package fixplan

import (
	"context"
	"sync/atomic"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// openPlans is the word for the drawer with the plans to choose from. The other words are steps.
const openPlans = "plan"

// plan is the page while it is open.
type plan struct {
	area fixplan.API
	rc   *router.Context
	data *design.Data[fixplan.Page]
	do   *design.Command
	// answered says that the next step is there because of an answer. It then takes the focus, which
	// was on a button that is gone.
	answered atomic.Bool
	// way is the path, which an answer changes too.
	way atomic.Pointer[h.ElRef]
	// card is the step to do now, and last the answer that brought it.
	card atomic.Pointer[h.ElRef]
	last *rx.Signal[*said]
}

// Page returns the page on the fixplan area.
func Page(area fixplan.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		p := &plan{area: area, rc: rc, do: design.NewCommand(ctx), data: design.Read(ctx, area.Page), last: rx.New[*said](nil)}
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Title:    kit.Msg("web.fixplan.title"),
				MoreFn:   p.more,
				ViewOnly: func(t *rx.Track) bool { page, ok := p.data.Get(t); return ok && !page.CanEdit },
				Opening:  func(t *rx.Track) *design.Opening { page, _ := p.data.Get(t); return opening(ctx, page) },
				Body: func(ctx context.Context) h.Node {
					return design.Load(ctx, design.LoadOpts[fixplan.Page]{Data: p.data, Lines: 10, View: p.body})
				},
			}),
			p.drawer(ctx),
		)
	}
}

func (p *plan) more(t *rx.Track) []widgets.MenuEntry {
	if page, ok := p.data.Get(t); !ok || page.Empty {
		return nil
	}
	return []widgets.MenuEntry{
		{ID: openPlans, Label: kit.Msg("web.fixplan.plan"), OnSelect: func() { p.rc.SetQuery(design.OpenKey, openPlans) }},
		{ID: "health", Label: kit.Msg("web.fixplan.health"), OnSelect: func() { p.rc.Navigate("/health") }},
	}
}

// contents says which parts there are to draw.
type contents struct{ empty, canEdit, finished bool }

func (p *plan) body(ctx context.Context, page rx.Getter[fixplan.Page]) h.Node {
	return h.Key(func(t *rx.Track) contents {
		now := page(t)
		return contents{now.Empty, now.CanEdit, now.Now >= len(now.Steps)}
	}, func(ctx context.Context, c contents) h.Node {
		if c.empty {
			return nothingYet(ctx, c.canEdit)
		}
		items := []part{func(ctx context.Context) h.Node { return p.path(ctx, page) }}
		if !c.finished {
			// It is the one thing to do here, so it has the whole width.
			items = append(items, func(ctx context.Context) h.Node { return p.now(ctx, page) })
		} else {
			items = append(items, func(ctx context.Context) h.Node { return p.lately(ctx, page) })
		}
		items = append(items, creditReports)
		return widgets.Stack(ctx, widgets.StackOpts{Items: items})
	})
}

func nothingYet(ctx context.Context, canEdit bool) h.Node {
	o := widgets.EmptyOpts{Title: kit.Msg("web.fixplan.empty.title"), Text: kit.Msg("web.fixplan.empty.text"), HeadingLevel: 2}
	if canEdit {
		o.Actions = []widgets.Action{{ID: "add", Label: kit.Msg("web.fixplan.empty.add"), Href: "/accounts?open=" + design.OpenNew}}
	}
	return widgets.EmptyState(ctx, o)
}

// creditReports is here until Credit habits has it.
func creditReports(ctx context.Context) h.Node {
	return kit.Disclosure(ctx, kit.DisclosureOpts{Summary: kit.Msg("web.fixplan.credit"), Quiet: true, Body: func(ctx context.Context) h.Node {
		return h.Fragment(
			h.P(ds.Prose, kit.Msg("web.fixplan.credit.text").Node(ctx)),
			h.Div(kit.Link(ctx, kit.LinkOpts{Label: kit.Msg("web.fixplan.credit.link"), Href: "https://www.annualcreditreport.com", External: true, Standalone: true})),
			h.P(ds.Prose, kit.Msg("web.fixplan.credit.note").Node(ctx)),
		)
	}})
}

// answer saves what a person says about a step. No message follows: the path moves on, and the next
// step says what was answered.
func (p *plan) answer(step fixplan.StepKind, answer fixplan.Answer, then func()) {
	p.do.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			receipt, err := p.area.Answer(ctx, step, answer)
			if err != nil {
				p.answered.Store(false)
			}
			return receipt, err
		},
		Then: func(receipt kernel.Receipt) {
			p.last.Set(&said{step, answer, receipt})
			then()
		},
	})
}
