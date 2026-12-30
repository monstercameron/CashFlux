// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// setupPage asks for everything a new household needs, the currency included.
const setupPage = "/setup"

// starting reports that the first steps are worth showing. Somebody who may only look cannot take
// them. When every account is archived, the answer says how to go on.
func (s sheet) starting() bool {
	return s.CanEdit && !s.Setup.AllArchived && !s.Setup.Dismissed && !s.Setup.Done()
}

// setup lists the first steps, the ones already taken included, and how many those are.
func (p *home) setup(ctx context.Context) h.Node {
	return design.Panel(ctx, widgets.PanelOpts{
		Title: kit.Msg("web.dashboard.setup.title"), HeadingLevel: 2,
		Subtitle: kit.Fn(func(t *rx.Track) string {
			s, _ := p.data.Get(t)
			all, taken := s.steps(), 0
			for _, step := range all {
				if step.done {
					taken++
				}
			}
			return i18n.T(ctx, "web.dashboard.setup.taken", design.Count("taken", taken), design.Count("all", len(all)))
		}),
		HeaderActions: []widgets.Action{{ID: "hide", Label: kit.Msg("web.dashboard.setup.hide"), Variant: kit.Ghost, OnClick: func() {
			p.change("web.dashboard.done.setup", p.area.DismissSetup)
		}}},
		Actions: []widgets.Action{{ID: "help", Label: kit.Msg("web.dashboard.setup.help"), Variant: kit.Ghost, Href: "/help"}},
		Body: func(ctx context.Context) h.Node {
			return list(ctx, "web.dashboard.setup.title", design.Field(p.data, func(s sheet) []design.Row { return stepRows(ctx, s) }))
		},
	})
}

// step is one of the first steps. waits says that it cannot be taken before there is an account.
type step struct {
	id, href    string
	done, waits bool
}

// steps are the first steps in their order. The first account of all is asked for by the setup page,
// which settles the currency with it.
func (s sheet) steps() []step {
	account := addAccount
	if s.Empty {
		account = setupPage
	}
	return []step{
		{id: "account", href: account, done: s.Setup.Account},
		{id: "transaction", href: "/transactions?open=new", done: s.Setup.Transaction, waits: !s.Setup.Account},
		{id: "budget", href: "/budgets?open=new", done: s.Setup.Budget},
		{id: "goal", href: "/goals?open=new", done: s.Setup.Goal},
	}
}

// stepRows says of each step what it is good for and whether it is done.
func stepRows(ctx context.Context, s sheet) []design.Row {
	var out []design.Row
	for _, step := range s.steps() {
		name := "web.dashboard.setup." + step.id
		row := design.Row{ID: step.id, Title: i18n.T(ctx, name), Detail: i18n.T(ctx, name+".why"), Href: step.href, Reading: i18n.T(ctx, "web.dashboard.setup.open")}
		switch {
		case step.done:
			row.Href, row.Reading, row.Tone = "", i18n.T(ctx, "web.dashboard.setup.done"), design.Good
		case step.waits:
			row.Href, row.Reading = "", i18n.T(ctx, "web.dashboard.setup.waits")
		}
		row.BriefReading = !step.waits || step.done
		out = append(out, row)
	}
	return out
}
