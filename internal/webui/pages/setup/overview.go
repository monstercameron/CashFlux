// SPDX-License-Identifier: MIT

package setup

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// starts is where each of the first steps begins.
var starts = map[setup.FirstStep]string{
	setup.FirstTransaction: "/transactions?open=new", setup.FirstBudget: "/budgets?open=new", setup.FirstGoal: "/goals?open=new",
}

// overview is the page when nothing is left to ask: what is known, and what makes it useful.
func (g *guide) overview(ctx context.Context) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.setup.title"), Groups: design.Field(g.data, func(page setup.Page) []design.Group {
				return groups(ctx, page)
			})})
		},
		func(ctx context.Context) h.Node {
			return buttons(ctx, widgets.Action{ID: "home", Label: kit.Msg("web.setup.home"), OnClick: func() { g.rc.Navigate(home) }})
		},
	}})
}

func groups(ctx context.Context, page setup.Page) []design.Group {
	known := design.Group{ID: "known", Title: i18n.T(ctx, "web.setup.all.known")}
	for _, state := range page.Steps {
		known.Rows = append(known.Rows, design.Row{
			ID: string(state.Step), Title: i18n.T(ctx, "web.setup."+string(state.Step)), Href: whereItIs(state.Step), Reading: reading(ctx, page, state),
		})
	}
	ahead := design.Group{ID: "ahead", Title: i18n.T(ctx, "web.setup.all.ahead")}
	for _, step := range page.Ahead {
		ahead.Rows = append(ahead.Rows, design.Row{ID: string(step), Title: i18n.T(ctx, "web.setup.ahead."+string(step)), Href: starts[step]})
	}
	if len(ahead.Rows) == 0 {
		return []design.Group{known}
	}
	return []design.Group{known, ahead}
}

// whereItIs is where an answer can be seen and changed. Once amounts are recorded, another currency needs
// an exchange rate, which the settings ask for.
func whereItIs(step setup.Step) string {
	if step == setup.Currency {
		return "/settings?view=currencies"
	}
	return address(step)
}

func reading(ctx context.Context, page setup.Page, state setup.StepState) string {
	switch {
	case state.Skipped:
		return i18n.T(ctx, "web.setup.all.skipped")
	case state.Step == setup.Currency:
		return currencyName(page.Currency)
	}
	return i18n.Plural(ctx, "web.setup.all."+string(state.Step), float64(state.Count), i18n.Int("count", state.Count))
}
