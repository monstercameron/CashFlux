// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// starting reports that the first steps are worth showing. Somebody who may only look cannot take
// them, and an empty Home has one step only: the setup page asks for the rest.
func (s sheet) starting() bool {
	return s.CanEdit && !s.Empty && !s.Setup.Dismissed && !s.Setup.Done()
}

// welcome says what will be here once there is an account. The setup page also asks for the currency,
// which the form for an account does not settle for the household.
func (p *home) welcome(context.Context) h.Node {
	return h.Key(design.Field(p.data, func(s sheet) bool { return s.CanEdit }), func(ctx context.Context, canEdit bool) h.Node {
		o := widgets.EmptyOpts{Title: kit.Msg("web.dashboard.empty.title"), Text: kit.Msg("web.dashboard.empty.text"), HeadingLevel: 2}
		if canEdit {
			o.Actions = []widgets.Action{{ID: "first", Label: kit.Msg("web.dashboard.empty.start"), Href: "/setup"}}
		}
		return widgets.EmptyState(ctx, o)
	})
}

// setup lists the first steps, the ones already taken included.
func (p *home) setup(ctx context.Context) h.Node {
	return widgets.Panel(ctx, widgets.PanelOpts{
		Title: kit.Msg("web.dashboard.setup.title"), HeadingLevel: 2,
		HeaderActions: []widgets.Action{{ID: "hide", Label: kit.Msg("web.dashboard.setup.hide"), Variant: kit.Ghost, OnClick: func() {
			p.change("web.dashboard.done.setup", p.area.DismissSetup)
		}}},
		Actions: []widgets.Action{{ID: "help", Label: kit.Msg("web.dashboard.setup.help"), Variant: kit.Ghost, Href: "/help"}},
		Body: func(ctx context.Context) h.Node {
			return list(ctx, "web.dashboard.setup.title", design.Field(p.data, func(s sheet) []design.Row { return steps(ctx, s) }))
		},
	})
}

func steps(ctx context.Context, s sheet) []design.Row {
	step := func(id, label, href string, done bool) design.Row {
		if done {
			return design.Row{ID: id, Title: i18n.T(ctx, label), Reading: i18n.T(ctx, "web.dashboard.setup.done"), Tone: design.Good}
		}
		return design.Row{ID: id, Title: i18n.T(ctx, label), Href: href}
	}
	return []design.Row{
		step("account", "web.dashboard.setup.account", "/accounts?open=new", s.Setup.Account),
		step("transaction", "web.dashboard.setup.transaction", "/transactions?open=new", s.Setup.Transaction),
		step("budget", "web.dashboard.setup.budget", "/budgets?open=new", s.Setup.Budget),
		step("goal", "web.dashboard.setup.goal", "/goals?open=new", s.Setup.Goal),
	}
}
